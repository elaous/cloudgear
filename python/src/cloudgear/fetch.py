"""Route URLs and clients for a Router: urls, url_from, fetch, fetch_path, fetch_via, listen."""

from __future__ import annotations

import hashlib
import json
import logging
import os
import re
import threading
import urllib.error
import urllib.request
from dataclasses import dataclass
from socketserver import ThreadingMixIn
from typing import Any
from urllib.parse import parse_qsl, quote, urlencode, urljoin, urlsplit
from wsgiref.simple_server import WSGIRequestHandler, WSGIServer, make_server

from .functions import _PARAM, _SCHEME_URL, ANY_METHOD, METHODS, Context, Request, Result, build_input, parse_body, parse_query

logger = logging.getLogger("cloudgear")

PLACEHOLDER_ORIGIN = "http://router.invalid"
_ABSOLUTE_INPUT = re.compile(r"^(?:[a-z][a-z\d+.-]*://|//|\\\\)", re.IGNORECASE | re.ASCII)
_CLOUDFRONT_HOST = re.compile(r"\.cloudfront\.net$", re.IGNORECASE)


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args: Any, **kwargs: Any) -> None:
        return None


_opener = urllib.request.build_opener(_NoRedirect)


@dataclass
class FetchResponse:
    status: int
    headers: dict[str, str]
    body: bytes
    cookies: list[str]

    @property
    def ok(self) -> bool:
        return 200 <= self.status < 300

    def text(self) -> str:
        return self.body.decode("utf-8", errors="replace")

    def json(self) -> Any:
        return json.loads(self.text())


@dataclass
class _Target:
    kind: str
    base: str


def encode_uri_component(text: str) -> str:
    return quote(text, safe="-_.!~*'()")


class Serving:
    def __init__(self) -> None:
        self.lock = threading.Lock()
        self.server: WSGIServer | None = None
        self.thread: threading.Thread | None = None
        self.origin = ""


def _served_by_cdn(api: Any) -> bool:
    if api is None:
        return False
    if api.via:
        return True
    return bool(api.url) and bool(_CLOUDFRONT_HOST.search(urlsplit(api.url).hostname or ""))


def resolver(router: Any):
    mode = router.mode()
    endpoints = None
    if mode == "remote":
        endpoints = router._remote.endpoints_for(router.provider)
        if endpoints is None:
            raise RuntimeError("Remote mode needs deployed endpoints; run cloudgear apply or pass endpoints")
    with router._serving.lock:
        local = router._serving.origin
    api_domain = None
    if endpoints is not None:
        api_domain = router._cert_domain or (endpoints.api.domain if endpoints.api else None)
    if api_domain:
        kind = "cdn" if not router._cert_domain and _served_by_cdn(endpoints.api) else "api"
        return lambda route: _Target(kind, f"https://{api_domain}")
    if endpoints is None and not local:
        raise RuntimeError("No deployed endpoints and the router is not listening; call listen() first")

    def resolve(route: Any) -> _Target | None:
        base = endpoints.routes.get(route.key) if endpoints is not None else local
        if not base:
            return None
        return _Target("function" if endpoints is not None else "local", base.rstrip("/"))

    return resolve


def urls(router: Any) -> dict[str, str]:
    resolve = resolver(router)
    out: dict[str, str] = {}
    for route in router._routes:
        target = resolve(route)
        if target:
            out[route.name] = target.base + route.path
    return out


def route_url(router: Any, name: str, params: dict[str, Any] | None = None, cdn_base: str | None = None) -> str:
    params = params or {}
    route = next((r for r in router._routes if r.name == name), None)
    if route is None:
        known = ", ".join(r.name for r in router._routes) or "none"
        raise ValueError(f'No route named "{name}"; known routes: {known}')
    template = urls(router).get(name) if cdn_base is None else f"{cdn_base}{route.path}"
    if not template:
        raise ValueError(f'Route "{name}" has no URL yet; deploy it or call listen() first')
    unused = set(params)

    def fill(match: re.Match[str]) -> str:
        key = match.group(1)
        if key not in params:
            raise ValueError(f'Route "{name}" needs the path parameter "{key}"')
        unused.discard(key)
        value = str(params[key])
        if value in (".", ".."):
            raise ValueError(f'Path parameter "{key}" of route "{name}" cannot be "{value}"')
        return encode_uri_component(value)

    filled = _PARAM.sub(fill, template)
    if unused:
        listed = ", ".join(f'"{k}"' for k in params if k in unused)
        raise ValueError(f'Route "{name}" has no path parameter {listed}')
    return filled


def _check_method(method: str) -> str:
    upper = method.upper()
    if upper not in METHODS:
        raise ValueError(f'Unsupported HTTP method "{method}", expected one of {", ".join(METHODS)}')
    return upper


def _set_digest(headers: dict[str, str], payload: bytes) -> None:
    for key in [k for k in headers if k.lower() == "x-amz-content-sha256"]:
        del headers[key]
    headers["x-amz-content-sha256"] = hashlib.sha256(payload).hexdigest()


def _add_cdn_digest(headers: dict[str, str], method: str, payload: bytes) -> None:
    has_body = len(payload) > 0 or method in ("POST", "PUT", "PATCH")
    if has_body and not any(k.lower() == "x-amz-content-sha256" for k in headers):
        headers["x-amz-content-sha256"] = hashlib.sha256(payload).hexdigest()


def _query_text(values: Any) -> str:
    if isinstance(values, str):
        return urlencode(parse_qsl(values.lstrip("?"), keep_blank_values=True))
    pairs: list[tuple[str, str]] = []
    for key, value in dict(values).items():
        for item in value if isinstance(value, (list, tuple)) else [value]:
            if item is not None:
                pairs.append((str(key), _scalar(item)))
    return urlencode(pairs)


def _scalar(value: Any) -> str:
    if isinstance(value, bool):
        return "true" if value else "false"
    return str(value)


def _timeout_of(router: Any, override: float | None) -> float:
    if override is None:
        return router._remote.timeout
    if not override > 0:
        raise ValueError("timeout must be positive")
    return override


def _send(method: str, url: str, headers: dict[str, str], body: bytes | None, timeout: float) -> FetchResponse:
    request = urllib.request.Request(url, data=body, headers=headers, method=method)
    try:
        response = _opener.open(request, timeout=timeout)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        data = response.read()
        status = response.status if hasattr(response, "status") else response.code
        message = response.headers
    out: dict[str, str] = {}
    for name in {k.lower() for k in message.keys()}:
        if name != "set-cookie":
            out[name] = ", ".join(message.get_all(name) or [])
    return FetchResponse(status, out, data, message.get_all("set-cookie") or [])


def _encode_body(body: Any, headers: dict[str, str]) -> bytes:
    def has(name: str) -> bool:
        return any(k.lower() == name for k in headers)

    if isinstance(body, str):
        return body.encode("utf-8")
    if isinstance(body, (bytes, bytearray)):
        return bytes(body)
    if isinstance(body, (dict, list)):
        if not has("content-type"):
            headers["content-type"] = "application/json"
        return json.dumps(body, separators=(",", ":"), ensure_ascii=False, allow_nan=False).encode("utf-8")
    raise TypeError("fetch body must be a string, bytes, a dict or a list")


def fetch_route(router: Any, name: str, *, method: str | None = None, headers: dict[str, str] | None = None,
                body: Any = None, query: Any = None, form: dict[str, Any] | None = None,
                params: dict[str, Any] | None = None, cdn_base: str | None = None,
                timeout: float | None = None) -> FetchResponse:
    target = route_url(router, name, params, cdn_base)
    route = next(r for r in router._routes if r.name == name)
    verb = _check_method(method or ("GET" if route.method == ANY_METHOD else route.method))
    if query is not None:
        extra = _query_text(query)
        if extra:
            target += ("&" if "?" in target else "?") + extra
    out_headers = dict(headers or {})
    payload = b""
    if form is not None:
        if body is not None:
            raise ValueError("Pass body or form, not both")
        body = urlencode([(k, _scalar(v)) for k, v in form.items() if v is not None])
        if not any(k.lower() == "content-type" for k in out_headers):
            out_headers["content-type"] = "application/x-www-form-urlencoded"
    if body is not None:
        if verb in ("GET", "HEAD"):
            raise ValueError(f"A {verb} request cannot have a body")
        payload = _encode_body(body, out_headers)
    if cdn_base is not None:
        _add_cdn_digest(out_headers, verb, payload)
    elif verb in ("POST", "PUT", "PATCH"):
        _set_digest(out_headers, payload)
    return _send(verb, target, out_headers, payload if (payload or verb in ("POST", "PUT", "PATCH")) else None, _timeout_of(router, timeout))


_STRIP = re.compile(r"[\t\n\r]")
_PATH_SAFE = "/%:@!$&'()*+,;=-._~"
_QUERY_SAFE = "/%:@!$&'()*+,;=-._~?"


def _normalize_input(text: str) -> str:
    text = _STRIP.sub("", text).split("#", 1)[0].replace("\\", "/")
    path, question, query = text.partition("?")
    segments = [
        {"%2e": ".", "%2e%2e": ".."}.get(segment.lower(), segment) for segment in path.split("/")
    ]
    out = quote("/".join(segments), safe=_PATH_SAFE)
    return out + question + quote(query, safe=_QUERY_SAFE)


def _parse_client_path(text: str) -> tuple[str, str]:
    if _ABSOLUTE_INPUT.match(text):
        raise ValueError(f'fetch takes a path and query without a host, got "{text}"; the router owns the host')
    resolved = urlsplit(urljoin(PLACEHOLDER_ORIGIN + "/", _normalize_input(text)))
    if resolved.netloc != urlsplit(PLACEHOLDER_ORIGIN).netloc:
        raise ValueError(f'fetch takes a path and query without a host, got "{text}"; the router owns the host')
    return resolved.path or "/", resolved.query


def _pick_route(router: Any, pathname: str, requested: str | None):
    matches = []
    for route in router._routes:
        try:
            if route.matcher.match(pathname) is not None:
                matches.append(route)
        except ValueError:
            raise ValueError(f'Malformed path "{pathname}"') from None
    if not matches:
        raise ValueError(f'No route matches "{pathname}"')
    methods = list(dict.fromkeys(r.method for r in matches))

    def find(method: str):
        return next((r for r in matches if router._accepts(r, method)), None)

    if requested is None:
        defaults = list(dict.fromkeys("GET" if m == ANY_METHOD else m for m in methods))
        if len(defaults) > 1:
            raise ValueError(f'"{pathname}" matches routes for {", ".join(methods)}; pass method=')
        return find(defaults[0]), defaults[0]
    verb = _check_method(requested)
    route = find(verb)
    if route is None:
        raise ValueError(f'Method {verb} is not allowed for "{pathname}"; allowed: {", ".join(methods)}')
    return route, verb


def fetch_path(router: Any, text: str, *, method: str | None = None, headers: dict[str, str] | None = None,
               body: str | bytes | None = None, cdn_base: str | None = None,
               timeout: float | None = None) -> FetchResponse:
    pathname, query = _parse_client_path(text)
    route, verb = _pick_route(router, pathname, method)
    if cdn_base is not None:
        target = _Target("cdn", cdn_base)
    else:
        target = resolver(router)(route)
        if target is None:
            raise ValueError(f'Route "{route.name}" has no URL yet; deploy it or call listen() first')
    out_headers = dict(headers or {})
    payload = b""
    if body is not None:
        if verb in ("GET", "HEAD"):
            raise ValueError(f"A {verb} request cannot have a body")
        if isinstance(body, str):
            payload = body.encode("utf-8")
        elif isinstance(body, (bytes, bytearray)):
            payload = bytes(body)
        else:
            raise TypeError("fetch_path body must be a string or bytes")
    suffix = f"?{query}" if query else ""
    if target.kind == "function":
        from .remote import call_function

        params = route.matcher.match(pathname) or {}
        lowered = {k.lower(): v for k, v in out_headers.items()}
        try:
            parsed = parse_body(payload.decode("utf-8", errors="replace"), lowered.get("content-type", ""))
        except ValueError:
            raise ValueError("Malformed request body") from None
        data = build_input(parsed, parse_query(query), params)
        request = Request(verb, f"{pathname}{suffix}", lowered, payload)
        result: Result = call_function(router, router._remote, route, data, Context(), request)
        return FetchResponse(result.status, result.headers, result.raw if result.raw is not None else result.body.encode(), result.cookies)
    if target.kind == "cdn":
        _add_cdn_digest(out_headers, verb, payload)
    has_body = len(payload) > 0 or verb in ("POST", "PUT", "PATCH")
    return _send(verb, f"{target.base}{pathname}{suffix}", out_headers, payload if has_body else None, _timeout_of(router, timeout))


def fetch_via(router: Any, base: str, text: str, **options: Any) -> FetchResponse:
    base = base.rstrip("/")
    if text.startswith("/") or text.startswith("\\") or _SCHEME_URL.match(text):
        return fetch_path(router, text, cdn_base=base, **{k: v for k, v in options.items() if k in ("method", "headers", "body", "timeout")})
    return fetch_route(router, text, cdn_base=base, **options)


class _Threading(ThreadingMixIn, WSGIServer):
    daemon_threads = True


class _Quiet(WSGIRequestHandler):
    def log_message(self, *args: Any) -> None:
        pass


def listen(router: Any, port: int | None = None, host: str = "") -> dict[str, str]:
    """Serve the routes (nothing inside Lambda) and return their URLs."""
    if os.environ.get("AWS_LAMBDA_FUNCTION_NAME"):
        return {}
    mode = router.mode()
    if mode == "remote" and router._remote.endpoints_for(router.provider) is None:
        raise RuntimeError("Remote mode needs deployed endpoints; run cloudgear apply or pass endpoints")
    serving: Serving = router._serving
    with serving.lock:
        if serving.server is not None:
            raise RuntimeError("The router is already listening; call close() first")
        chosen = port if port is not None else int(os.environ.get("PORT", "3000"))
        server = make_server(host, chosen, router, server_class=_Threading, handler_class=_Quiet)
        serving.server = server
        serving.origin = f"http://localhost:{server.server_port}"
        serving.thread = threading.Thread(target=server.serve_forever, daemon=True)
        serving.thread.start()
    logger.info("cloudgear: %d route(s) on %s (%s)", len(router._routes), serving.origin, mode)
    return urls(router)


def close(router: Any) -> None:
    serving: Serving = router._serving
    with serving.lock:
        server, thread = serving.server, serving.thread
        serving.server = serving.thread = None
        serving.origin = ""
    if server is not None:
        server.shutdown()
        server.server_close()
        if thread is not None:
            thread.join(timeout=5)
