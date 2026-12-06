import json
import re
from pathlib import Path

import pytest

from cloudgear.database import Database, assert_database_name, assert_region_id
from cloudgear.debug import redact
from cloudgear.iam import (
    Policy,
    assert_policy_document,
    assert_policy_name,
    broad_statements,
)
from cloudgear.instance import Instance
from cloudgear.network import Network
from cloudgear.registry import Registry, assert_repository_name
from cloudgear.stream import Stream, assert_stream_name

CASES = json.loads((Path(__file__).resolve().parents[2] / "tests" / "conformance" / "declarations.json").read_text(encoding="utf-8"))


def run(table, fn):
    assert table
    for case in table:
        if "error" in case:
            with pytest.raises(ValueError, match=re.escape(case["error"])):
                fn(case["in"])
        else:
            assert fn(case["in"]) == case["out"], case["in"]


def checked(assert_name):
    def check(name):
        assert_name(name)
        return name

    return check


def snake(options):
    options = dict(options or {})
    converted = {re.sub(r"([A-Z])", lambda m: "_" + m.group(1).lower(), key): value for key, value in options.items()}
    if "network" in converted:
        converted["network"] = Network(converted["network"]["provider"])
    return converted


def declaration(cls):
    def build(case):
        cls(case["provider"], case["name"], **snake(case.get("options")))
        return True

    return build


def document_valid(document):
    assert_policy_document(document)
    return True


def network(case):
    Network(case["provider"], **snake(case.get("options")))
    return True


def policy(case):
    Policy(case["provider"], name=case["name"], document=case["document"])
    return True


def test_repository_name():
    run(CASES["repositoryName"], checked(assert_repository_name))


def test_stream_name():
    run(CASES["streamName"], checked(assert_stream_name))


def test_database_name():
    run(CASES["databaseName"], checked(assert_database_name))


def test_region_id():
    run(CASES["regionId"], checked(assert_region_id))


def test_policy_name():
    run(CASES["policyName"], assert_policy_name)


def test_policy_document():
    run(CASES["policyDocument"], document_valid)


def test_broad_statements():
    run(CASES["broadStatements"], broad_statements)


def test_instance():
    run(CASES["instance"], declaration(Instance))


def test_network():
    run(CASES["network"], network)


def test_registry():
    run(CASES["registry"], declaration(Registry))


def test_stream():
    run(CASES["stream"], declaration(Stream))


def test_database():
    run(CASES["database"], declaration(Database))


def test_policy():
    run(CASES["policy"], policy)


def test_redact():
    run(CASES["redact"], redact)
