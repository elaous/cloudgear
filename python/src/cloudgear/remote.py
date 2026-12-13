"""Calls to deployed functions: SigV4-signed POSTs of the invoke payload."""

from __future__ import annotations

import base64
import gzip
import logging
import os
import re
import urllib.error
from urllib.parse import urlparse
import urllib.request
import zlib
from typing import Any

from .functions import INVOKE_CONTENT_TYPE, ROUTE_HEADER, Context, Request, Result, _dumps, _error

logger = logging.getLogger("cloudgear")

_FUNCTION_URL_HOST = re.compile(r"\.lambda-url\.([a-z0-9-]+)\.on\.aws(?:\.cn)?$")
_HOP_BY_HOP = {"connection", "content-length", "transfer-encoding"}


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args: Any, **kwargs: Any) -> None:
        return None


_opener = urllib.request.build_opener(_NoRedirect)


def _auth_mode(router: Any, config: Any, endpoints: Any) -> str:
    if config.authentication:
        return config.authentication
    if endpoints is not None and endpoints.auth:
        return endpoints.auth
    return "iam" if router.provider == "aws" else "none"


def serialize_request(request: Request) -> dict[str, Any]:
    headers = {k: v for k, v in request.headers.items() if k not in _HOP_BY_HOP}
    scheme = "https" if request.headers.get("x-forwarded-proto") == "https" else "http"
    url = f"{scheme}://{request.headers.get('host') or 'localhost'}{request.url}"
    out: dict[str, Any] = {"method": request.method, "url": url, "headers": headers}
    if request.body and request.method not in ("GET", "HEAD"):
        out["body"] = base64.b64encode(request.body).decode()
    return out


def call_function(router: Any, config: Any, route: Any, data: dict[str, Any], context: Context, request: Request) -> Result:
    endpoints = config.endpoints_for(router.provider)
    target = endpoints.routes.get(route.key) if endpoints else None
    if not target:
        return _error(502, f'No deployed endpoint for "{route.key}"')
    payload: dict[str, Any] = {"input": data, "context": {}}
    if context.auth is not None:
        payload["context"] = {"auth": {"subject": context.auth.subject, "claims": context.auth.claims}}
    if route.want_request:
        payload["request"] = serialize_request(request)
    try:
        body = _dumps(payload).encode("utf-8")
    except (TypeError, ValueError):
        return _error(500, "Internal Server Error")
    headers = {"content-type": INVOKE_CONTENT_TYPE, ROUTE_HEADER: route.key}
    token_header = (config.token_header or getattr(router.authenticate, "header", None) or "").lower()
    if token_header and token_header != "authorization" and not route.public and request.headers.get(token_header):
        headers[token_header] = request.headers[token_header]
    try:
        if _auth_mode(router, config, endpoints) == "iam":
            headers = _sign(config, target, body, headers)
        status, reply_headers, reply_cookies, payload = _post(target, body, headers, config.timeout)
    except Exception:  # noqa: BLE001
        logger.exception("cloudgear: remote call to %s failed", route.key)
        return _error(502, "Function unreachable")
    return _result(status, reply_headers, reply_cookies, payload)


def _is_text_type(content_type: str) -> bool:
    kind = content_type.split(";", 1)[0].strip().lower()
    return not kind or kind.startswith("text/") or kind.endswith(("json", "xml", "javascript", "x-www-form-urlencoded"))


def _result(status: int, headers: dict[str, str], cookies: list[str], payload: bytes) -> Result:
    if _is_text_type(headers.get("content-type", "")):
        try:
            return Result(status, headers, payload.decode("utf-8"), cookies)
        except UnicodeDecodeError:
            pass
    return Result(status, headers, "", cookies, payload)


def region_from_url(url: str) -> str | None:
    """The AWS region a Lambda function URL names, or None."""
    match = _FUNCTION_URL_HOST.search(urlparse(url).hostname or "")
    return match.group(1) if match else None


def _sign(config: Any, url: str, body: bytes, headers: dict[str, str]) -> dict[str, str]:
    from botocore.auth import SigV4Auth
    from botocore.awsrequest import AWSRequest

    region = region_from_url(url) or config.region or os.environ.get("AWS_REGION") or os.environ.get("AWS_DEFAULT_REGION")
    if not region:
        raise RuntimeError(f"Cannot determine the AWS region for {url}; set region= or AWS_REGION")
    if config.credentials is not None:
        credentials = config.credentials()
    else:
        credentials = config.default_credentials().get_frozen_credentials()
    aws_request = AWSRequest(method="POST", url=url, data=body, headers=dict(headers))
    SigV4Auth(credentials, "lambda", region).add_auth(aws_request)
    return {str(k): str(v) for k, v in aws_request.headers.items()}


def _post(url: str, body: bytes, headers: dict[str, str], timeout: float) -> tuple[int, dict[str, str], list[str], bytes]:
    request = urllib.request.Request(url, data=body, headers=headers, method="POST")
    try:
        response = _opener.open(request, timeout=timeout)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        raw = response.read()
        status = response.status if hasattr(response, "status") else response.code
        message = response.headers
    encoding = (message.get("content-encoding") or "").lower()
    if encoding == "gzip":
        raw = gzip.decompress(raw)
    elif encoding == "deflate":
        try:
            raw = zlib.decompress(raw)
        except zlib.error:
            raw = zlib.decompress(raw, -15)
    out: dict[str, str] = {}
    for name in set(k.lower() for k in message.keys()):
        if name in _HOP_BY_HOP or name in ("content-encoding", "set-cookie"):
            continue
        out[name] = ", ".join(message.get_all(name) or [])
    return status, out, message.get_all("set-cookie") or [], raw
