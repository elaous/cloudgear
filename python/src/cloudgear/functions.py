"""HTTP functions: declare routes, serve them in process or from AWS Lambda."""

from __future__ import annotations

import base64
import ipaddress
import json
import logging
import os
import re
import threading
import time
from collections import OrderedDict
from dataclasses import dataclass, field
from typing import Any, Callable
from urllib.parse import quote, unquote_to_bytes, urlencode, urlsplit

logger = logging.getLogger("cloudgear")

METHODS = ("GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS")
ANY_METHOD = "*"
INVOKE_CONTENT_TYPE = "application/vnd.cloudgear.invoke+json"
ROUTE_HEADER = "x-cloudgear-route"
MAX_TRACKED_CLIENTS = 10_000
MAX_BODY_BYTES = 6 * 1024 * 1024

_PARAM = re.compile(r"\{([A-Za-z_$][A-Za-z0-9_$]*)\}")
_SCHEME_URL = re.compile(r"^[a-z][a-z\d+.-]*://", re.IGNORECASE | re.ASCII)


@dataclass
class Principal:
    subject: str
    claims: dict[str, Any] = field(default_factory=dict)


@dataclass
class EventInfo:
    id: str
    type: str
    source: str
    time: str | None = None


@dataclass
class Request:
    """The original HTTP request, for routes declared with request=True."""

    method: str
    url: str
    headers: dict[str, str]
    body: bytes = b""
    params: dict[str, str] = field(default_factory=dict)

    @property
    def query(self) -> dict[str, str | list[str]]:
        """Query parameters; a repeated name maps to a list; path params win."""
        values = parse_query(urlsplit(self.url).query)
        merged: dict[str, str | list[str]] = {key: items if len(items) > 1 else items[0] for key, items in values.items()}
        merged.update(self.params)
        return merged

    @property
    def cookies(self) -> dict[str, str]:
        """Cookie header pairs, percent-decoded when valid."""
        return parse_cookies(self._header("cookie"))

    @property
    def parsed_body(self) -> Any:
        """The body by content type; NO_BODY when empty; raises ValueError if malformed."""
        return parse_body(self.body.decode("utf-8", errors="replace"), self._header("content-type"))

    def _header(self, name: str) -> str:
        for key, value in self.headers.items():
            if key.lower() == name:
                return value
        return ""


@dataclass
class Context:
    auth: Principal | None = None
    event: EventInfo | None = None
    request: Request | None = None


@dataclass
class Response:
    """A handler result with a status, headers and cookies of its own."""

    body: Any = None
    status: int = 200
    headers: dict[str, str] = field(default_factory=dict)
    cookies: list[str] = field(default_factory=list)
    # When set, sent as is instead of `body` encoded as JSON.
    raw: bytes | None = None


def respond_bytes(data: bytes, content_type: str, status: int = 200, headers: dict[str, str] | None = None, cookies: list[str] | None = None) -> Response:
    """A Response sent as raw bytes with a content type; Lambda returns it base64-encoded."""
    return Response(None, status, {"content-type": content_type, **(headers or {})}, list(cookies or []), bytes(data))


class Error(Exception):
    """Raised by a handler to answer with a status and a message."""

    def __init__(self, status: int, message: str):
        super().__init__(f"{status} {message}")
        self.status = status
        self.message = message


@dataclass
class Result:
    status: int
    headers: dict[str, str] = field(default_factory=dict)
    body: str = ""
    cookies: list[str] = field(default_factory=list)
    raw: bytes | None = None


@dataclass
class RateLimit:
    """Allow `limit` requests per key in each `window` seconds, counted per process."""

    limit: int
    window: float
    key: Callable[[Request], str] | None = None
    trust_proxy: bool = False
    trusted_hops: int | None = None


Handler = Callable[[dict[str, Any], Context], Any]
Authenticator = Callable[[Request], "Principal | None"]


def _error(status: int, message: str, headers: dict[str, str] | None = None) -> Result:
    return Result(status, {"content-type": "application/json", **(headers or {})}, _dumps({"error": message}))


def _dumps(value: Any) -> str:
    return json.dumps(value, separators=(",", ":"), ensure_ascii=False, allow_nan=False)


def _reject_constant(name: str) -> Any:
    raise ValueError(f"Invalid JSON constant {name}")


def _loads(text: str) -> Any:
    return json.loads(text, parse_constant=_reject_constant)


def _split_target(target: str) -> tuple[str, str]:
    path, _, query = target.partition("?")
    return path.partition("#")[0] or "/", query.partition("#")[0]


def _origin_path(url: str) -> str:
    """The path of an absolute URL, or of an origin-form target."""
    if "://" in url:
        return urlsplit(url).path or "/"
    return _split_target(url)[0]


def _is_js_space(ch: str) -> bool:
    return ch != "\x85" and (ch.isspace() or ch == "﻿")


def _js_strip(text: str) -> str:
    start, end = 0, len(text)
    while start < end and _is_js_space(text[start]):
        start += 1
    while end > start and _is_js_space(text[end - 1]):
        end -= 1
    return text[start:end]


def _js_fields(text: str) -> list[str]:
    fields: list[str] = []
    current: list[str] = []
    for ch in text:
        if _is_js_space(ch):
            if current:
                fields.append("".join(current))
                current = []
        else:
            current.append(ch)
    if current:
        fields.append("".join(current))
    return fields


# --- cron ------------------------------------------------------------------

_MONTHS = ["JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"]
_DAYS = ["SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"]
_CRON_FIELDS = [
    ("minute", 0, 59, None),
    ("hour", 0, 23, None),
    ("day-of-month", 1, 31, None),
    ("month", 1, 12, _MONTHS),
    ("day-of-week", 0, 7, _DAYS),
]
_CRON_PART = re.compile(r"(\*|[A-Za-z0-9]+(?:-[A-Za-z0-9]+)?)(?:/(\d+))?", re.ASCII)


def normalize_cron(expression: str) -> str:
    """Validate a five-field UTC cron expression and return it with single spaces."""
    trimmed = _js_strip(expression)
    fields = _js_fields(trimmed) or [""]
    if len(fields) != 5:
        raise ValueError(
            f'Invalid cron "{trimmed}": expected 5 fields (minute hour day-of-month month day-of-week), '
            f"got {len(fields)}; seconds are not supported"
        )
    for field_text, spec in zip(fields, _CRON_FIELDS):
        _parse_cron_field(field_text, spec)
    if re.fullmatch(r"(?i)2|FEB", fields[3]) and re.fullmatch(r"[0-9]+", fields[2]) and int(fields[2]) > 29:
        raise ValueError(f'Invalid cron "{trimmed}": February never has day {fields[2]}')
    return " ".join(fields)


def _parse_cron_field(text: str, spec: tuple[str, int, int, list[str] | None]) -> None:
    name, low_limit, high_limit, names = spec
    for part in text.split(","):
        match = _CRON_PART.fullmatch(part)
        if not match:
            raise ValueError(f'Invalid cron {name} "{text}"')
        if match.group(2) is not None and not 1 <= int(match.group(2)) <= high_limit:
            raise ValueError(f'Invalid cron {name} step in "{text}": expected 1-{high_limit}')
        if match.group(1) == "*":
            continue
        values = [_cron_value(token, spec, text) for token in match.group(1).split("-")]
        if len(values) == 2 and values[0] > values[1]:
            raise ValueError(f'Invalid cron {name} range "{text}"')


def _cron_value(token: str, spec: tuple[str, int, int, list[str] | None], text: str) -> int:
    name, low_limit, high_limit, names = spec
    value = -1
    if names and token.upper() in names:
        value = names.index(token.upper()) + (1 if name == "month" else 0)
    elif re.fullmatch(r"[0-9]+", token):
        value = int(token)
    if not low_limit <= value <= high_limit:
        raise ValueError(f'Invalid cron {name} "{text}": {token} is outside {low_limit}-{high_limit}')
    return value


# --- request parsing -------------------------------------------------------


def _unescape(text: str) -> str:
    raw = text.replace("+", " ")
    return unquote_to_bytes(raw).decode("utf-8", errors="replace")


def parse_query(raw: str) -> dict[str, list[str]]:
    """Split on "&" and decode leniently, as URLSearchParams does."""
    values: dict[str, list[str]] = {}
    for pair in raw.split("&"):
        if not pair:
            continue
        key, _, value = pair.partition("=")
        values.setdefault(_unescape(key), []).append(_unescape(value))
    return values


NO_BODY = object()
_NO_BODY = NO_BODY
_BAD_ESCAPE = re.compile(r"%(?![0-9A-Fa-f]{2})")


def parse_cookies(header: str) -> dict[str, str]:
    cookies: dict[str, str] = {}
    for pair in header.split(";"):
        at = pair.find("=")
        if at < 1:
            continue
        value = pair[at + 1 :].strip()
        if not _BAD_ESCAPE.search(value):
            try:
                value = unquote_to_bytes(value).decode("utf-8")
            except UnicodeDecodeError:
                pass
        cookies[pair[:at].strip()] = value
    return cookies


def parse_body(text: str, content_type: str) -> Any:
    """Read a body by content type; returns the _NO_BODY marker for an empty one."""
    if not text:
        return _NO_BODY
    if "json" in content_type:
        return _loads(text)
    if "application/x-www-form-urlencoded" in content_type:
        return {key: values[-1] for key, values in parse_query(text).items()}
    return text


def build_input(body: Any, query: dict[str, list[str]], params: dict[str, str]) -> dict[str, Any]:
    """Body fields, then query parameters, then path parameters; later ones win."""
    merged: dict[str, Any] = {}
    if isinstance(body, dict):
        merged.update(body)
    elif body is not _NO_BODY:
        merged["body"] = body
    for key, values in query.items():
        merged[key] = values if len(values) > 1 else values[0]
    merged.update(params)
    return merged


def _plain_input(text: str, content_type: str, query: str, params: dict[str, str]) -> dict[str, Any]:
    """A handler's input from a non-invoke request; raises ValueError for a malformed body."""
    return build_input(parse_body(text, content_type), parse_query(query), params)


class _Path:
    def __init__(self, path: str):
        if not path.startswith("/"):
            raise ValueError(f'Route path "{path}" must start with "/"')
        self.params: list[str] = []
        source = ""
        last = 0
        for match in _PARAM.finditer(path):
            source += re.escape(path[last : match.start()]) + "([^/]+)"
            self.params.append(match.group(1))
            last = match.end()
        source += re.escape(path[last:])
        self.source = f"^{source}/?\\Z"
        self.regex = re.compile(self.source)

    def match(self, pathname: str) -> dict[str, str] | None:
        """Decoded path parameters, or None; raises ValueError for a malformed escape."""
        matched = self.regex.match(pathname)
        if not matched:
            return None
        params: dict[str, str] = {}
        for name, value in zip(self.params, matched.groups()):
            try:
                if _BAD_ESCAPE.search(value):
                    raise ValueError("Malformed path")
                params[name] = unquote_to_bytes(value).decode("utf-8")
            except UnicodeDecodeError as exc:
                raise ValueError("Malformed path") from exc
        return params


@dataclass
class _Route:
    method: str
    path: str
    key: str
    name: str
    public: bool
    want_request: bool
    matcher: _Path
    handler: Handler
    schedules: list[tuple[str, dict[str, Any] | None]]
    events: list[str]


def _normalize_peer(peer: str | None) -> str:
    """Drops brackets, zone ID and the IPv4-mapped form; IPv6 is compressed lowercase."""
    host = (peer or "").strip()
    if host.startswith("[") and host.endswith("]"):
        host = host[1:-1]
    host = host.split("%", 1)[0]
    try:
        address = ipaddress.ip_address(host)
    except ValueError:
        return host.lower()
    if isinstance(address, ipaddress.IPv6Address) and address.ipv4_mapped is not None:
        return str(address.ipv4_mapped)
    return str(address)


class _Limiter:
    def __init__(self, config: RateLimit, clock: Callable[[], float] = time.monotonic):
        if config.trusted_hops is not None and (
            isinstance(config.trusted_hops, bool) or not isinstance(config.trusted_hops, int) or config.trusted_hops < 1
        ):
            raise ValueError("rate_limit trusted_hops must be a positive integer")
        if config.key is None and not config.trust_proxy and config.trusted_hops is None:
            raise ValueError("rate_limit needs a key function, or trust_proxy=True to use X-Forwarded-For")
        if config.limit < 1 or config.window <= 0:
            raise ValueError("rate_limit needs a positive limit and window")
        self.config = config
        self.clock = clock
        self.lock = threading.Lock()
        self.windows: OrderedDict[str, list[float]] = OrderedDict()

    def key(self, request: Request, peer: str | None = None) -> str:
        if self.config.key is not None:
            return self.config.key(request)
        entries = [entry.strip() for entry in request.headers.get("x-forwarded-for", "").split(",")]
        hops = self.config.trusted_hops
        if hops is None:
            chosen = entries[0]
        else:
            chosen = entries[-hops] if len(entries) >= hops else ""
        return chosen or _normalize_peer(peer) or "unknown"

    def check(self, request: Request, peer: str | None = None) -> Result | None:
        key = self.key(request, peer)
        now = self.clock()
        with self.lock:
            window = self.windows.get(key)
            if window is not None and now - window[0] >= self.config.window:
                del self.windows[key]
                window = None
            if window is None:
                if len(self.windows) >= MAX_TRACKED_CLIENTS:
                    self.windows.popitem(last=False)
                window = [now, 0]
                self.windows[key] = window
            window[1] += 1
            if window[1] <= self.config.limit:
                return None
            remaining = window[0] + self.config.window - now
        retry_after = max(1, -int(-remaining // 1))
        return _error(429, "Too many requests", {"retry-after": str(retry_after)})


def _to_result(output: Any) -> Result:
    response = output if isinstance(output, Response) else Response(output)
    if not 100 <= response.status <= 999:
        return _error(500, "Internal Server Error")
    headers = {k.lower(): v for k, v in response.headers.items()}
    if response.raw is not None and response.status != 204:
        return Result(response.status, headers, "", list(response.cookies), response.raw)
    if response.body is None or response.status == 204:
        return Result(response.status, headers, "", list(response.cookies))
    try:
        text = _dumps(response.body)
    except (TypeError, ValueError):
        return _error(500, "Internal Server Error")
    return Result(response.status, {"content-type": "application/json", **headers}, text, list(response.cookies))


def _invoke(handler: Handler, data: dict[str, Any], context: Context) -> Result:
    try:
        return _to_result(handler(data, context))
    except Error as failure:
        if not 100 <= failure.status <= 999:
            return _error(500, "Internal Server Error")
        return _error(failure.status, failure.message)
    except Exception:  # noqa: BLE001 - every handler failure answers 500
        logger.exception("cloudgear: handler error")
        return _error(500, "Internal Server Error")


class _MalformedPath(Exception):
    pass


class Router:
    """Declares HTTP routes and serves them in process (WSGI) or from Lambda."""

    def __init__(
        self,
        provider: str,
        *,
        authenticate: Authenticator | None = None,
        rate_limit: RateLimit | None = None,
        mode: str | None = None,
        endpoints: dict[str, str] | None = None,
        endpoints_file: str | None = None,
        authentication: str | None = None,
        credentials: Callable[[], Any] | None = None,
        region: str | None = None,
        token_header: str | None = None,
        timeout: float = 60,
        cert_domain: str | None = None,
        artifact: str | None = None,
        architecture: str | None = None,
        function_name: str | None = None,
        runtime: str | None = None,
        handler: str | None = None,
    ):
        """`artifact` is the deployed zip; the other deployment options need it."""
        if provider not in ("aws", "gcp", "azure"):
            raise ValueError(f'Provider must be "aws", "gcp" or "azure", got "{provider}"')
        _check_artifact(provider, artifact, architecture, function_name, runtime, handler)
        self.artifact = artifact
        self.architecture = architecture
        self.function_name = function_name
        self.runtime = runtime
        self.handler = handler
        self.provider = provider
        self.authenticate = authenticate
        self._limiter = _Limiter(rate_limit) if rate_limit else None
        if not timeout > 0:
            raise ValueError("timeout must be positive")
        self._routes: list[_Route] = []
        self._cert_domain = cert_domain or ""
        from .fetch import Serving

        self._serving = Serving()
        if mode not in (None, "local", "remote"):
            raise ValueError('mode must be "local" or "remote"')
        self._remote = _RemoteConfig(mode, endpoints, endpoints_file, authentication, credentials, region, token_header, timeout)

    def mode(self) -> str:
        """"remote" when deployed endpoints exist (or mode="remote"), else "local"."""
        if self._remote.mode:
            return self._remote.mode
        return "remote" if self._remote.endpoints_for(self.provider) else "local"

    def url(
        self,
        method: str,
        path: str,
        handler: Handler | None = None,
        *,
        name: str | None = None,
        public: bool = False,
        request: bool = False,
        schedule: str | tuple[str, dict[str, Any]] | list[Any] | None = None,
        on: str | list[str] | None = None,
    ):
        """Register a route; without a handler it returns a decorator."""
        if handler is None:
            def decorator(fn: Handler) -> Handler:
                self.url(method, path, fn, name=name, public=public, request=request, schedule=schedule, on=on)
                return fn

            return decorator

        verb = ANY_METHOD if method == ANY_METHOD else method.upper()
        if verb != ANY_METHOD and verb not in METHODS:
            raise ValueError(f'Unsupported HTTP method "{method}", expected one of {", ".join(METHODS)} or "{ANY_METHOD}"')
        key = f"{verb} {path}"
        if any(r.key == key for r in self._routes):
            raise ValueError(f'Route "{key}" is already registered')
        function_name = getattr(handler, "__name__", "")
        route_name = name if name is not None else (function_name if function_name != "<lambda>" else "") or key
        if not route_name:
            raise ValueError(f'Route "{key}": name must not be empty')
        if route_name.startswith("/") or route_name.startswith("\\") or _SCHEME_URL.match(route_name):
            raise ValueError(
                f'Route "{key}": name "{route_name}" must not start with "/" or "\\" or look like a URL; fetch would read it as a path'
            )
        if any(r.name == route_name for r in self._routes):
            raise ValueError(f'Route name "{route_name}" is already used; pass name= to tell routes apart')
        schedules = _schedules(schedule)
        events = [on] if isinstance(on, str) else list(on or [])
        if any(not e for e in events):
            raise ValueError(f'Route "{key}": event type must not be empty')
        self._routes.append(
            _Route(verb, path, key, route_name, public, request, _Path(path), handler, schedules, events)
        )
        return self

    def urls(self) -> dict[str, str]:
        """Each route name's URL, with path parameters left as {placeholders}."""
        from . import fetch

        return fetch.urls(self)

    def url_from(self, name: str, params: dict[str, Any] | None = None) -> str:
        """The URL of a named route with its path parameters filled."""
        from . import fetch

        return fetch.route_url(self, name, params)

    def fetch(self, name: str, **options: Any):
        """Call a route by name: method, headers, body, form, query, params."""
        from . import fetch

        return fetch.fetch_route(self, name, **options)

    def fetch_path(self, path: str, **options: Any):
        """Call the route matching a path and query (no host): method, headers, body."""
        from . import fetch

        return fetch.fetch_path(self, path, **options)

    def fetch_via(self, base: str, target: str, **options: Any):
        """Call a route by name or path through a CDN base URL."""
        from . import fetch

        return fetch.fetch_via(self, base, target, **options)

    def listen(self, port: int | None = None, host: str = "") -> dict[str, str]:
        """Serve the routes over HTTP in a background thread; returns the route URLs."""
        from . import fetch

        return fetch.listen(self, port, host)

    def close(self) -> None:
        """Stop the server started by listen()."""
        from . import fetch

        fetch.close(self)

    @property
    def routes(self) -> list[str]:
        return [r.name for r in self._routes]

    # -- matching --

    def _accepts(self, route: _Route, method: str) -> bool:
        if route.method == method:
            return True
        if route.method != ANY_METHOD:
            return False
        return not any(o.method == method and o.matcher.source == route.matcher.source for o in self._routes)

    def _authenticate(self, request: Request, route: _Route | None) -> tuple[Principal | None, Result | None]:
        if self.authenticate is None or (route is not None and route.public):
            return None, None
        try:
            principal = self.authenticate(request)
        except Exception:  # noqa: BLE001
            logger.exception("cloudgear: authentication failed")
            return None, _error(503, "Authentication unavailable")
        if principal is None:
            return None, _error(401, "Unauthorized", {"www-authenticate": "Bearer"})
        return principal, None

    # -- serving --

    def handle(
        self, method: str, target: str, headers: dict[str, str] | None = None, body: bytes = b"", peer: str | None = None
    ) -> Result:
        """Serve one request; `target` is the path with its query string, `peer` the socket address."""
        if len(body) > MAX_BODY_BYTES:
            return _error(413, "Payload too large")
        headers = {k.lower(): v for k, v in (headers or {}).items()}
        path, query_string = _split_target(target)
        request = Request(method.upper(), target, headers, body)
        if self._limiter:
            limited = self._limiter.check(request, peer)
            if limited:
                return limited
        try:
            served = self._serve(request, path, query_string, headers, body, request.method)
            if served is None and request.method == "HEAD":
                served = self._serve(request, path, query_string, headers, body, "GET")
                if served is not None:
                    served.body, served.raw = "", None
            return served if served is not None else self._not_found(path)
        except _MalformedPath:
            return _error(400, "Malformed path")

    def _match(self, route: _Route, path: str) -> dict[str, str] | None:
        try:
            return route.matcher.match(path)
        except ValueError:
            raise _MalformedPath from None

    def _serve(
        self, request: Request, path: str, query_string: str, headers: dict[str, str], body: bytes, method: str
    ) -> Result | None:
        for route in self._routes:
            params = self._match(route, path)
            if params is None or not self._accepts(route, method):
                continue
            principal, rejected = self._authenticate(request, route)
            if rejected:
                return rejected
            try:
                data = _plain_input(body.decode("utf-8", errors="replace"), headers.get("content-type", ""), query_string, params)
            except ValueError:
                return _error(400, "Malformed request body")
            request.params = params
            context = Context(auth=principal, request=request if route.want_request else None)
            try:
                remote = self.mode() == "remote"
            except Exception:  # noqa: BLE001
                logger.exception("cloudgear: endpoints")
                return _error(502, "Function unreachable")
            result = _remote_call(self, route, data, context, request) if remote else _invoke(route.handler, data, context)
            if request.method == "HEAD" and route.method != "HEAD":
                result.body, result.raw = "", None
            return result
        return None

    def _not_found(self, path: str) -> Result:
        allowed = {r.method for r in self._routes if r.method != ANY_METHOD and self._match(r, path) is not None}
        if not allowed:
            return _error(404, "Not found")
        if "GET" in allowed:
            allowed.add("HEAD")
        return _error(405, "Not found", {"allow": ", ".join(m for m in METHODS if m in allowed)})

    def __call__(self, environ: dict[str, Any], start_response: Callable[..., Any]) -> list[bytes]:
        """WSGI entry point."""
        try:
            body = _read_body(environ)
        except ValueError:
            rejected = _error(400, "Malformed request body")
        except OverflowError:
            rejected = _error(413, "Payload too large")
        else:
            rejected = None
        if rejected is not None:
            start_response(f"{rejected.status} {_reason(rejected.status)}", list(rejected.headers.items()))
            return [rejected.body.encode("utf-8")]
        headers = {
            key[5:].replace("_", "-").lower(): value for key, value in environ.items() if key.startswith("HTTP_")
        }
        if environ.get("CONTENT_TYPE"):
            headers["content-type"] = environ["CONTENT_TYPE"]
        raw_path = environ.get("RAW_URI") or environ.get("REQUEST_URI")
        if raw_path is None:
            raw_path = quote(environ.get("PATH_INFO", "/")) + (f"?{environ['QUERY_STRING']}" if environ.get("QUERY_STRING") else "")
        result = self.handle(environ["REQUEST_METHOD"], raw_path, headers, body, environ.get("REMOTE_ADDR") or None)
        out = list(result.headers.items()) + [("set-cookie", c) for c in result.cookies]
        start_response(f"{result.status} {_reason(result.status)}", out)
        payload = result.raw if result.raw is not None else result.body.encode("utf-8")
        return [payload] if payload else []

    # -- lambda --

    def lambda_handler(
        self,
        *,
        trust_context: bool = False,
        route: str | None = None,
        prepare: Callable[[], Any] | None = None,
    ) -> Callable[[dict[str, Any], Any], Any]:
        """Return a Lambda handler serving function URL, scheduled and bus events.

        `prepare` runs once before the first event and is retried after a failure.
        """
        lock = threading.Lock()
        prepared = [prepare is None]

        def ready() -> None:
            with lock:
                if not prepared[0]:
                    prepare()
                    prepared[0] = True

        def handler(event: dict[str, Any], _context: Any = None) -> Any:
            http_event = isinstance(event, dict) and "requestContext" in event and _method(event)
            try:
                ready()
            except Exception:  # noqa: BLE001
                if not http_event:
                    raise
                logger.exception("cloudgear: preparation failed")
                return _lambda_response(_error(500, "Function initialization failed"))
            if http_event:
                return _lambda_response(self._serve_event(event, trust_context))
            return self._serve_async(event, route)

        return handler

    # -- cloud functions --

    def gcp_handler(self, *, prepare: Callable[[], Any] | None = None) -> Callable[[Any], Any]:
        """Return a Cloud Functions (Flask) HTTP handler serving the routes.

        The request context is never trusted. `prepare` runs once and is retried after a failure.
        """
        lock = threading.Lock()
        prepared = [prepare is None]

        def handler(request: Any) -> Any:
            try:
                with lock:
                    if not prepared[0]:
                        prepare()
                        prepared[0] = True
            except Exception:  # noqa: BLE001
                logger.exception("cloudgear: preparation failed")
                return _gcp_response(_error(500, "Function initialization failed"))
            try:
                event = _gcp_event(request.method, _gcp_target(request), _gcp_headers(request.headers), request.get_data())
                return _gcp_response(self._serve_event(event, False))
            except Exception:  # noqa: BLE001
                logger.exception("cloudgear: handler error")
                return _gcp_response(_error(500, "Internal Server Error"))

        return handler

    def foreign(
        self,
        method: str,
        path: str,
        *,
        zip: str,
        handler: str = "bootstrap",
        architecture: str | None = None,
        name: str | None = None,
        public: bool = False,
        schedule: str | tuple[str, dict[str, Any]] | list[Any] | None = None,
        on: str | list[str] | None = None,
    ):
        """Register a handler built elsewhere and uploaded as a zip; in process it answers 500.

        `name` names the route, as in TypeScript; the deployed function's name is read by the CLI.
        """
        if not zip:
            raise ValueError(f'Route "{method.upper()} {path}": a foreign handler needs a zip')
        if architecture not in (None, "x86_64", "arm64"):
            raise ValueError(f'Route "{method.upper()} {path}": architecture must be "x86_64" or "arm64", got "{architecture}"')

        def run(_data: dict[str, Any], _context: Context) -> Any:
            raise RuntimeError(f'The foreign handler "{zip}" runs only when deployed')

        run.__name__ = ""
        return self.url(method, path, run, name=name, public=public, schedule=schedule, on=on)

    def _lookup(self, method: str, path: str) -> tuple[_Route | None, dict[str, str] | None, bool]:
        def find(accepted: str):
            for candidate in self._routes:
                if candidate.method == accepted:
                    params = candidate.matcher.match(path)
                    if params is not None:
                        return candidate, params
            return None, None

        for accepted in (method, ANY_METHOD):
            found, params = find(accepted)
            if found:
                return found, params, method == "HEAD" and accepted != "HEAD"
        if method == "HEAD":
            found, params = find("GET")
            return found, params, found is not None
        return None, None, False

    def _serve_event(self, event: dict[str, Any], trust_context: bool) -> Result:
        raw_headers = event.get("headers")
        headers = (
            {str(k).lower(): v for k, v in raw_headers.items() if isinstance(v, str)} if isinstance(raw_headers, dict) else {}
        )
        method = _method(event).upper()
        content_type = headers.get("content-type", "")
        invoked = content_type.startswith(INVOKE_CONTENT_TYPE)
        raw_body = event.get("body") if isinstance(event.get("body"), str) else ""
        early: Result | None = None
        body_bytes = b""
        if event.get("isBase64Encoded") and raw_body:
            try:
                body_bytes = base64.b64decode(raw_body, validate=True)
            except ValueError:
                early = _error(400, "Malformed request body")
        else:
            body_bytes = raw_body.encode("utf-8")
        text = body_bytes.decode("utf-8", errors="replace")

        raw_path = event["rawPath"] if isinstance(event.get("rawPath"), str) and event["rawPath"] else "/"
        query = event["rawQueryString"] if isinstance(event.get("rawQueryString"), str) else ""
        raw_cookies = event.get("cookies")
        cookies = [c for c in raw_cookies if isinstance(c, str)] if isinstance(raw_cookies, list) else []
        if cookies:
            headers = {**headers, "cookie": "; ".join(cookies)}
        host = headers.get("host") or "function.invalid"
        http_request = Request(method, f"https://{host}{raw_path}" + (f"?{query}" if query else ""), headers, body_bytes)

        payload: dict[str, Any] = {}
        forwarded_auth: Principal | None = None
        original: dict[str, Any] | None = None
        route_method, route_path = method, raw_path
        if invoked and early is None:
            try:
                payload = _loads(text or "{}")
                if not isinstance(payload, dict) or not isinstance(payload.get("input"), dict):
                    raise ValueError
            except ValueError:
                early = _error(400, "Malformed invoke payload: expected { input, context }")
            else:
                if trust_context:
                    context_field = payload.get("context")
                    auth = context_field.get("auth") if isinstance(context_field, dict) else None
                    if isinstance(auth, dict) and isinstance(auth.get("subject"), str):
                        claims = auth.get("claims")
                        forwarded_auth = Principal(auth["subject"], claims if isinstance(claims, dict) else {})
                    candidate = payload.get("request")
                    if (
                        isinstance(candidate, dict)
                        and isinstance(candidate.get("method"), str)
                        and isinstance(candidate.get("url"), str)
                        and isinstance(candidate.get("headers"), dict)
                    ):
                        original = candidate
                        route_method = candidate["method"].upper()
                        try:
                            route_path = _origin_path(candidate["url"])
                        except ValueError:
                            original = None
                            early = _error(400, "Malformed invoke payload: expected { input, context }")

        try:
            route, params, head_only = self._lookup(route_method, route_path)
        except ValueError:
            route, params, head_only = None, None, False
            early = early or _error(400, "Malformed path")

        http_request.params = params or {}
        principal, rejected = self._authenticate(http_request, route)
        if rejected:
            return rejected
        if early:
            return early
        if route is None:
            try:
                return self._not_found(route_path)
            except _MalformedPath:
                return _error(400, "Malformed path")

        context = Context(auth=principal)
        if invoked:
            data = payload["input"]
            if context.auth is None:
                context.auth = forwarded_auth
            if route.want_request:
                context.request = http_request
                if original is not None:
                    try:
                        raw = base64.b64decode(original["body"], validate=True) if original.get("body") else b""
                    except ValueError:
                        return _error(400, "Malformed invoke payload: expected { input, context }")
                    context.request = Request(
                        original["method"].upper(), original["url"], {str(k).lower(): str(v) for k, v in original["headers"].items()}, raw, params or {}
                    )
        else:
            try:
                data = _plain_input(text, content_type, query, params or {})
            except ValueError:
                return _error(400, "Malformed request body")
            if route.want_request:
                context.request = http_request
        result = _invoke(route.handler, data, context)
        if head_only and not invoked:
            result.body, result.raw = "", None
        return result

    def _serve_async(self, event: Any, route_name: str | None) -> Any:
        if not isinstance(event, dict) or "requestContext" in event:
            raise ValueError("unsupported event: expected a Lambda function URL request, a scheduled event or a bus event")
        detail_type = event.get("detail-type")
        source = event.get("source")
        if source == "aws.events" and ("detail-type" not in event or detail_type == "Scheduled Event"):
            return self._run_schedule(event, route_name)
        if isinstance(detail_type, str) and isinstance(source, str):
            return self._run_bus(event, route_name)
        raise ValueError("unsupported event: expected a Lambda function URL request, a scheduled event or a bus event")

    def _async_route(self, route_name: str | None, declares: Callable[[_Route], bool], kind: str) -> _Route:
        if route_name:
            for candidate in self._routes:
                if candidate.name == route_name:
                    if not declares(candidate):
                        raise ValueError(f'Route "{route_name}" does not declare this {kind}')
                    return candidate
            raise ValueError(f'No route named "{route_name}" for the {kind} event')
        found = [r for r in self._routes if declares(r)]
        if not found:
            raise ValueError(f"No route handles the {kind} event")
        if kind == "schedule" and len(found) > 1:
            raise ValueError("Several routes declare a schedule; pass route= to pick the one this function runs")
        return found[0]

    def _run_schedule(self, event: dict[str, Any], route_name: str | None) -> Any:
        target = self._async_route(route_name, lambda r: bool(r.schedules), "schedule")
        data: dict[str, Any] = {}
        if event.get("time") is not None:
            data["scheduledTime"] = event["time"]
        resources = event.get("resources")
        if isinstance(resources, list) and resources and resources[0] is not None:
            data["rule"] = resources[0]
        extra = event.get("cloudgear")
        query = extra.get("query") if isinstance(extra, dict) else None
        if isinstance(query, dict):
            data["query"] = query
        context = Context()
        if target.want_request:
            context.request = _synthetic_request("schedule", data, query if isinstance(query, dict) else None)
        return self._run_async(target, data, context, "Scheduled", 400)

    def _run_bus(self, event: dict[str, Any], route_name: str | None) -> Any:
        event_type = event["detail-type"]
        target = self._async_route(route_name, lambda r: event_type in r.events, "event")
        detail = event.get("detail")
        data = detail if isinstance(detail, dict) else {"detail": detail}
        info = EventInfo(
            id=event["id"] if isinstance(event.get("id"), str) else "",
            type=event_type,
            source=event["source"],
            time=event["time"] if isinstance(event.get("time"), str) else None,
        )
        context = Context(event=info)
        if target.want_request:
            context.request = _synthetic_request("event", data)
        return self._run_async(target, data, context, "Event", 500)

    def _run_async(self, target: _Route, data: dict[str, Any], context: Context, label: str, fails_at: int) -> Any:
        result = _invoke(target.handler, data, context)
        if result.status >= fails_at:
            raise RuntimeError(f"{label} run failed with status {result.status}")
        if result.status >= 400:
            logger.warning("cloudgear: %s run answered %s; not retried", label, result.status)
        return _lambda_response(result)


def _synthetic_request(kind: str, data: dict[str, Any], query: dict[str, Any] | None = None) -> Request:
    """The request a handler declared with request=True sees for a non-HTTP trigger."""
    headers = {"content-type": "application/json"}
    url = f"https://{kind}.invalid/"
    if query is not None:
        headers["user-agent"] = "vercel-cron/1.0"
        if os.environ.get("CRON_SECRET"):
            headers["authorization"] = f"Bearer {os.environ['CRON_SECRET']}"
        url += "?" + urlencode({k: str(v) for k, v in query.items()})
    return Request("POST", url, headers, _dumps(data).encode())


def _gcp_target(request: Any) -> str:
    environ = getattr(request, "environ", None) or {}
    target = environ.get("RAW_URI") or environ.get("REQUEST_URI")
    if target:
        return target
    query = request.query_string.decode("latin-1") if getattr(request, "query_string", b"") else ""
    return quote(request.path or "/") + (f"?{query}" if query else "")


def _gcp_headers(headers: Any) -> dict[str, Any]:
    if hasattr(headers, "getlist"):
        return {name: headers.getlist(name) for name in set(headers.keys())}
    return dict(headers)


def _gcp_event(method: str, target: str, headers: dict[str, Any], body: bytes) -> dict[str, Any]:
    """A Cloud Functions request in the function URL event shape."""
    path, _, query = target.partition("?")
    event: dict[str, Any] = {
        "rawPath": path or "/",
        "rawQueryString": query,
        "headers": {
            name: ("; " if name.lower() == "cookie" else ", ").join(value) if isinstance(value, (list, tuple)) else value
            for name, value in headers.items()
        },
        "body": "",
        "requestContext": {"http": {"method": method}},
    }
    try:
        event["body"] = body.decode("utf-8")
    except UnicodeDecodeError:
        event["body"], event["isBase64Encoded"] = base64.b64encode(body).decode(), True
    return event


def _gcp_response(result: Result) -> tuple[bytes, int, list[tuple[str, str]]]:
    headers = list(result.headers.items()) + [("set-cookie", cookie) for cookie in result.cookies]
    if any("\r" in part or "\n" in part for pair in headers for part in pair):
        raise ValueError("response header holds a control character")
    return (result.raw if result.raw is not None else result.body.encode("utf-8")), result.status, headers


_FUNCTION_NAME = re.compile(r"[A-Za-z][A-Za-z0-9_-]{0,63}")
_RUNTIME = re.compile(r"python3\.[0-9]{1,2}")
_ENTRY_POINT = re.compile(r"[A-Za-z_][A-Za-z0-9_]{0,127}")
_HANDLER = re.compile(r"[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)+")


def _check_artifact(provider: str, artifact: str | None, architecture: str | None, function_name: str | None, runtime: str | None, handler: str | None) -> None:
    if artifact is None:
        for option, value in (("architecture", architecture), ("function_name", function_name), ("runtime", runtime), ("handler", handler)):
            if value is not None:
                raise ValueError(f"Router {option} needs artifact, the zip you built from this program")
        return
    if not artifact:
        raise ValueError("Artifact path must not be empty")
    if provider == "gcp" and architecture is not None:
        raise ValueError("Artifact architecture does not apply to provider gcp")
    if architecture not in (None, "x86_64", "arm64"):
        raise ValueError(f'Artifact architecture must be "x86_64" or "arm64", got "{architecture}"')
    if function_name is not None and not _FUNCTION_NAME.fullmatch(function_name):
        raise ValueError(f'Artifact function name "{function_name}" must start with a letter and use up to 64 letters, digits, "_" or "-"')
    if runtime is not None and not _RUNTIME.fullmatch(runtime):
        raise ValueError(f'Artifact runtime "{runtime}" must look like "python3.13"')
    if provider == "gcp":
        if handler is not None and not _ENTRY_POINT.fullmatch(handler):
            raise ValueError(f'Artifact handler "{handler}" must be the name of the function in main.py')
    elif handler is not None and (not _HANDLER.fullmatch(handler) or len(handler) > 128):
        raise ValueError(f'Artifact handler "{handler}" must be "module.function"')


def _schedules(schedule: Any) -> list[tuple[str, dict[str, Any] | None]]:
    if schedule is None:
        return []
    items = schedule if isinstance(schedule, list) else [schedule]
    out: list[tuple[str, dict[str, Any] | None]] = []
    for item in items:
        if isinstance(item, tuple):
            out.append((normalize_cron(item[0]), dict(item[1])))
        else:
            out.append((normalize_cron(item), None))
    return out


def _method(event: dict[str, Any]) -> str:
    context = event.get("requestContext")
    http = context.get("http") if isinstance(context, dict) else None
    method = http.get("method") if isinstance(http, dict) else None
    return method if isinstance(method, str) else ""


def _lambda_response(result: Result) -> dict[str, Any]:
    response: dict[str, Any] = {"statusCode": result.status, "headers": result.headers, "body": result.body}
    if result.raw is not None:
        response["body"], response["isBase64Encoded"] = base64.b64encode(result.raw).decode(), True
    if result.cookies:
        response["cookies"] = result.cookies
    return response


_REASONS = {200: "OK", 201: "Created", 202: "Accepted", 204: "No Content", 301: "Moved Permanently", 302: "Found",
            304: "Not Modified", 400: "Bad Request", 401: "Unauthorized", 403: "Forbidden", 404: "Not Found",
            405: "Method Not Allowed", 409: "Conflict", 413: "Payload Too Large", 422: "Unprocessable Entity", 429: "Too Many Requests",
            500: "Internal Server Error", 502: "Bad Gateway", 503: "Service Unavailable"}


def _read(stream: Any, count: int) -> bytes:
    try:
        return stream.read(count)
    except OSError:
        raise ValueError("body read failed") from None


def _read_body(environ: dict[str, Any]) -> bytes:
    stream = environ["wsgi.input"]
    declared = environ.get("CONTENT_LENGTH")
    if declared:
        length = int(declared)
        if length < 0:
            raise ValueError("negative length")
        if length > MAX_BODY_BYTES:
            raise OverflowError
        return _read(stream, length) if length else b""
    if "chunked" not in (environ.get("HTTP_TRANSFER_ENCODING") or "").lower():
        return b""
    chunks: list[bytes] = []
    size = 0
    while True:
        chunk = _read(stream, min(65536, MAX_BODY_BYTES + 1 - size))
        if not chunk:
            return b"".join(chunks)
        size += len(chunk)
        if size > MAX_BODY_BYTES:
            raise OverflowError
        chunks.append(chunk)


def _reason(status: int) -> str:
    return _REASONS.get(status, "Status")


@dataclass
class _RemoteConfig:
    mode: str | None
    endpoints: dict[str, str] | None
    file: str | None
    authentication: str | None
    credentials: Callable[[], Any] | None
    region: str | None
    token_header: str | None
    timeout: float = 60
    _loaded: Any = None
    _default_credentials: Any = None
    _done: bool = False
    _lock: threading.Lock = field(default_factory=threading.Lock)

    def default_credentials(self) -> Any:
        """boto3's refreshable credentials, resolved once."""
        with self._lock:
            if self._default_credentials is None:
                import boto3

                self._default_credentials = boto3.Session().get_credentials()
                if self._default_credentials is None:
                    raise RuntimeError("No AWS credentials found")
            return self._default_credentials

    def endpoints_for(self, provider: str):
        from .endpoints import Endpoints, load_endpoints

        if self.endpoints is not None:
            return Endpoints(dict(self.endpoints))
        with self._lock:
            if not self._done:
                self._loaded = load_endpoints(provider, self.file)
                self._done = True
            return self._loaded


def _remote_call(router: Router, route: _Route, data: dict[str, Any], context: Context, request: Request) -> Result:
    from .remote import call_function

    return call_function(router, router._remote, route, data, context, request)
