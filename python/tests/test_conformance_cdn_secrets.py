import json
import re
from pathlib import Path

import pytest

from cloudgear import cdn
from cloudgear.secrets import check_env_name, check_secret_name, parse_secret_path

ROOT = Path(__file__).resolve().parents[2] / "tests" / "conformance"
CDN = json.loads((ROOT / "cdn.json").read_text(encoding="utf-8"))
SECRETS = json.loads((ROOT / "secrets.json").read_text(encoding="utf-8"))


def run(table, fn):
    assert table
    for case in table:
        if "error" in case:
            with pytest.raises(ValueError, match=re.escape(case["error"])):
                fn(case["in"])
        else:
            assert fn(case["in"]) == case["out"], case["in"]


def test_object_path():
    run(CDN["objectPath"], cdn._object_path)


def test_secret_name():
    run(SECRETS["secretName"], check_secret_name)


def test_env_name():
    run(SECRETS["envName"], check_env_name)


def test_parse_path():
    assert SECRETS["parsePath"]
    for case in SECRETS["parsePath"]:
        if "error" in case:
            with pytest.raises(ValueError, match=re.escape(case["error"])):
                parse_secret_path(case["in"])
        else:
            assert parse_secret_path(case["in"]) == (case["prefix"], case["all"]), case["in"]
