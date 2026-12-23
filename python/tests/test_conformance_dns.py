import json
import re
import urllib.parse
from pathlib import Path

import pytest

from cloudgear import dns

CASES = json.loads((Path(__file__).resolve().parents[2] / "tests" / "conformance" / "dns.json").read_text(encoding="utf-8"))


def run(table, fn):
    assert table
    for case in table:
        if "error" in case:
            with pytest.raises(ValueError, match=re.escape(case["error"])):
                fn(case["in"])
        else:
            assert fn(case["in"]) == case["out"], case["in"]


def test_normalize_hostname():
    run(CASES["normalizeHostname"], dns.normalize_hostname)


def test_normalize_cert_domain():
    run(CASES["normalizeCertDomain"], dns.normalize_cert_domain)


def test_normalize_record_name():
    run(CASES["normalizeRecordName"], dns.normalize_record_name)


def test_wildcard_covers():
    for case in CASES["wildcardCovers"]:
        assert dns.wildcard_covers(case["pattern"], case["host"]) is case["out"]


def test_relative_name():
    for case in CASES["relativeName"]:
        if "error" in case:
            with pytest.raises(ValueError, match=re.escape(case["error"])):
                dns.relative_name(case["name"], case["zone"])
        else:
            assert dns.relative_name(case["name"], case["zone"]) == case["out"]


def test_default_zone():
    for case in CASES["defaultZone"]:
        assert dns.DNS("aws", case["domain"]).zone == case["zone"]


class FakeVercelApi:
    def __init__(self, pages):
        self.pages = pages
        self.calls = []

    def __call__(self, request, timeout):
        parsed = urllib.parse.urlparse(request.full_url)
        body = None if request.data is None else json.loads(request.data)
        self.calls.append([request.get_method(), parsed.path] + ([] if body is None else [body]))
        if request.get_method() != "GET":
            payload = {"uid": "new"}
        else:
            until = urllib.parse.parse_qs(parsed.query).get("until")
            index = int(until[0]) if until else 0
            nxt = index + 1 if index + 1 < len(self.pages) else None
            payload = {"records": self.pages[index], "pagination": {"count": len(self.pages[index]), "next": nxt, "prev": None}}

        class Response:
            status = 200

            def __enter__(self_):
                return self_

            def __exit__(self_, *a):
                return False

            def read(self_, limit=None):
                return json.dumps(payload).encode()

        return Response()


def test_vercel():
    assert CASES["vercel"]
    for case in CASES["vercel"]:
        api = FakeVercelApi(case["pages"])
        driver = dns.VercelDnsDriver("example.com", token="t", opener=api)
        args = case["args"]
        if case["op"] == "upsert":
            run_op = lambda: driver.upsert(dns.Record(args["name"], args["type"], args["values"], args.get("ttl")))
        elif case["op"] == "remove":
            run_op = lambda: driver.remove(args["name"], args["type"])
        else:
            run_op = lambda: driver.get(args["name"], args["type"])
        if "error" in case:
            with pytest.raises(Exception, match=re.escape(case["error"])):
                run_op()
            continue
        got = run_op()
        assert api.calls == case["calls"], case["name"]
        if case["op"] == "get":
            if case["out"] is None:
                assert got is None
            else:
                assert got.values == case["out"]["values"] and got.ttl == case["out"]["ttl"], case["name"]
