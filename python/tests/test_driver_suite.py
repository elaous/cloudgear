from importlib.resources import files
from pathlib import Path

import pytest

from cloudgear import blob, dns, secrets, table
from cloudgear.driver_suite import TABLE_SUITE_SCHEMA, blob_driver_suite, dns_driver_suite, secret_driver_suite, table_driver_suite
from cloudgear.drivers.memory import MemoryTableDriver
from cloudgear.drivers.memory_blob import MemoryBlobDriver
from cloudgear.drivers.memory_secrets import MemorySecretDriver

ZONE = "example.com"


def registered_blob():
    blob.register_blob_driver("azure", lambda location, region: MemoryBlobDriver(location))
    return blob.BlobStore("azure", "://suite-registered")._driver_()


def registered_secrets():
    secrets.register_secret_driver("aws", "ssm", lambda service, region, kms_key: MemorySecretDriver())
    return secrets.SecretStore("aws").driver()


def registered_table():
    table.register_table_driver("aws", lambda name, schema, region: MemoryTableDriver(name, schema))
    return table.Table("aws", "suite", partition_key=TABLE_SUITE_SCHEMA.partition_key, sort_key=TABLE_SUITE_SCHEMA.sort_key)._driver_()


def registered_dns():
    dns.register_dns_driver("aws", lambda zone, token: dns.create_memory_driver(zone))
    return dns.create_dns_driver("aws", ZONE)


SUITES = {
    "memory-blob": blob_driver_suite(lambda: MemoryBlobDriver("suite")),
    "registered-blob": blob_driver_suite(registered_blob),
    "memory-secrets": secret_driver_suite(MemorySecretDriver),
    "registered-secrets": secret_driver_suite(registered_secrets),
    "memory-table": table_driver_suite(lambda: MemoryTableDriver("suite", TABLE_SUITE_SCHEMA)),
    "registered-table": table_driver_suite(registered_table),
    "memory-dns": dns_driver_suite(ZONE, lambda: dns.create_memory_driver(ZONE)),
    "registered-dns": dns_driver_suite(ZONE, registered_dns),
}


@pytest.fixture(autouse=True)
def registries(monkeypatch):
    monkeypatch.setenv("CLOUDGEAR_TABLE_SUITE", "suite")
    for kind, module in {"BLOB": blob, "SECRETS": secrets, "TABLE": table, "DNS": dns}.items():
        monkeypatch.delenv(f"CLOUDGEAR_{kind}_DRIVER", raising=False)
        monkeypatch.setattr(module, "_factories", dict(module._factories))


@pytest.mark.parametrize("scenario", [pytest.param(s, id=f"{name}: {s.name}") for name, suite in SUITES.items() for s in suite])
def test_scenario(scenario):
    scenario.run()


def test_a_driver_that_loses_writes_fails_the_suite():
    class Forgetful(MemoryBlobDriver):
        def put(self, key, data, content_type):
            pass

    scenario = next(s for s in blob_driver_suite(lambda: Forgetful("forgetful")) if s.name == "put replaces an object")
    with pytest.raises(AssertionError, match=r"step 3 \(get\): expected '2nd', got None"):
        scenario.run()


def test_the_shipped_scenarios_are_the_shared_ones():
    shared = Path(__file__).resolve().parents[2] / "tests" / "conformance" / "drivers.json"
    assert files("cloudgear.driver_suite").joinpath("drivers.json").read_bytes() == shared.read_bytes()
