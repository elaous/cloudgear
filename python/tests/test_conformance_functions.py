import json
from pathlib import Path

import pytest

from cloudgear.functions import Request, _Path, build_input, parse_body, parse_query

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
        request = Request("POST", case["url"], case["headers"], case["body"].encode("utf-8"))
        assert request.query == case["query"], case
        assert request.cookies == case["cookies"], case
        if case.get("error"):
            with pytest.raises(ValueError):
                request.parsed_body
        else:
            assert request.parsed_body == case.get("parsed"), case
