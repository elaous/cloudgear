import json
import re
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
