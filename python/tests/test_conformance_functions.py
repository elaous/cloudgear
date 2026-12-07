import base64
import json
from pathlib import Path

import pytest

from cloudgear.functions import (
    NO_BODY,
    Request,
    Response,
    _gcp_event,
    _Path,
    _to_result,
    build_input,
    parse_body,
    parse_query,
)
from cloudgear.remote import region_from_url

FIXTURES = json.loads(
    (
        Path(__file__).resolve().parents[2] / "tests" / "conformance" / "functions.json"
    ).read_text(encoding="utf-8")
)


def test_path():
    assert FIXTURES["path"]
    for case in FIXTURES["path"]:
        if "url" not in case:
            with pytest.raises(ValueError, match=case["error"]):
                _Path(case["route"])
        elif "error" in case:
            with pytest.raises(ValueError):
                _Path(case["route"]).match(case["url"])
        else:
            assert _Path(case["route"]).match(case["url"]) == case["params"], case


def test_input():
    assert FIXTURES["input"]
    for case in FIXTURES["input"]:
        if case.get("error"):
            with pytest.raises(ValueError):
                parse_body(case["body"], case["type"])
            continue
        body = parse_body(case["body"], case["type"])
        got = build_input(body, parse_query(case["query"]), case["params"])
        assert got == case["out"], case


def test_request():
    assert FIXTURES["request"]
    for case in FIXTURES["request"]:
        body = base64.b64decode(case["base64"]) if "base64" in case else case.get("body", "").encode("utf-8")
        request = Request("POST", case["url"], case["headers"], body, case.get("params", {}))
        assert request.query == case["query"], case
        assert request.cookies == case["cookies"], case
        if case.get("error"):
            with pytest.raises(ValueError):
                _ = request.parsed_body
        elif "parsed" in case:
            assert request.parsed_body == case["parsed"], case
        else:
            assert request.parsed_body is NO_BODY, case


def test_gcp():
    assert FIXTURES["gcp"]
    for case in FIXTURES["gcp"]:
        if "rawBase64" in case:
            body = base64.b64decode(case["rawBase64"])
        else:
            body = case.get("rawBody", "").encode("utf-8")
        event = _gcp_event(case["method"], case.get("originalUrl") or case["url"], case["headers"], body)
        got = {
            "method": event["requestContext"]["http"]["method"],
            "path": event["rawPath"],
            "query": event["rawQueryString"],
            "headers": {name.lower(): value for name, value in event["headers"].items()},
            "body": event["body"],
        }
        assert event.get("isBase64Encoded", False) == case["out"].get("isBase64Encoded", False), case
        assert got == {k: v for k, v in case["out"].items() if k != "isBase64Encoded"}, case


def test_result():
    assert FIXTURES["result"]
    for case in FIXTURES["result"]:
        result = _to_result(Response(case.get("body"), case.get("status", 200), dict(case.get("headers", {}))))
        got = {"status": result.status, "headers": result.headers, "body": result.body}
        assert got == case["out"], case


def test_region():
    assert FIXTURES["region"]
    for case in FIXTURES["region"]:
        assert region_from_url(case["url"]) == case["region"], case
