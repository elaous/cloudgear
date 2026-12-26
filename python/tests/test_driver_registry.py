import os

import pytest

from cloudgear import blob, cache, events, mail, secrets, table
from cloudgear.blob import BlobStore, register_blob_driver
from cloudgear.cache import Cache
from cloudgear.events import EventBus, register_event_driver
from cloudgear.mail import Mailer, register_mail_driver
from cloudgear.secrets import SecretStore, register_secret_driver, secrets_loader
from cloudgear.table import Table, register_table_driver


@pytest.fixture(autouse=True)
def clean(monkeypatch):
    for name in ("TABLE", "MAIL", "EVENTS", "BLOB", "SECRETS"):
        monkeypatch.delenv(f"CLOUDGEAR_{name}_DRIVER", raising=False)
    saved = [dict(m._factories) for m in (table, mail, events, blob, secrets)]
    yield
    for module, factories in zip((table, mail, events, blob, secrets), saved):
        module._factories.clear()
        module._factories.update(factories)


def test_blob_unknown_provider_error_mentions_register():
    store = BlobStore("aws", "s3://my-bucket")
    store.provider = "nope"
    with pytest.raises(ValueError, match="register one with register_blob_driver"):
        store._driver_()


def test_mail_registry_uses_the_returned_driver():
    calls = []

    class Recording:
        def send(self, message):
            calls.append(message.subject)
            return "custom-1"

    register_mail_driver("aws", lambda region: Recording())
    assert Mailer("aws", "example.com", region="eu-west-1").send(to="a@example.com", subject="s", text="t") == "custom-1"
    assert calls == ["s"]


def test_events_registry_uses_the_returned_driver():
    seen = []

    class Recording:
        def publish(self, event):
            seen.append((event.type, event.source))
            return "custom-1"

    regions = []
    register_event_driver("aws", lambda region: regions.append(region) or Recording())
    assert EventBus("aws", name="orders", region="eu-west-1").publish("order.created", {"a": 1}) == "custom-1"
    assert regions == ["eu-west-1"] and seen[0][0] == "order.created"


def test_table_registry(monkeypatch):
    monkeypatch.setenv("CLOUDGEAR_TABLE_ITEMS", "items-real")
    from cloudgear.drivers.memory import MemoryTableDriver

    calls = []
    register_table_driver("aws", lambda name, schema, region: calls.append((name, region)) or MemoryTableDriver(name, schema))
    t = Table("aws", "items", partition_key="id", region="eu-west-1")
    t.put({"id": "a"})
    assert calls == [("items-real", "eu-west-1")]


def test_cache_engine_and_size():
    c = Cache("aws", "sessions")
    assert (c.engine, c.size) == ("valkey", "micro")
    c = Cache("aws", "sessions", engine="redis", size="small")
    assert (c.engine, c.size) == ("redis", "small")
    with pytest.raises(ValueError, match=r'Unsupported cache engine "dragonfly" \(supported: valkey, redis, memcached\)'):
        Cache("aws", "sessions", engine="dragonfly")
    with pytest.raises(ValueError, match=r'Unsupported cache size "huge" \(supported: micro, small, medium\)'):
        Cache("aws", "sessions", size="huge")


def test_blob_registry_receives_location_and_region():
    from cloudgear.drivers.memory_blob import MemoryBlobDriver

    seen = []
    register_blob_driver("aws", lambda location, region: seen.append((location, region)) or MemoryBlobDriver(location))
    store = BlobStore("aws", "s3://my-bucket", region="eu-west-1")
    store.put("a", "x")
    assert store.get_text("a") == "x" and seen == [(store.location, "eu-west-1")]


def test_memory_driver_env_wins_over_registered_factory(monkeypatch):
    monkeypatch.setenv("CLOUDGEAR_MAIL_DRIVER", "memory")
    monkeypatch.setenv("CLOUDGEAR_BLOB_DRIVER", "memory")
    calls = []
    register_mail_driver("aws", lambda region: calls.append("mail"))
    register_blob_driver("aws", lambda location, region: calls.append("blob"))
    Mailer("aws", "example.com").send(to="a@example.com", subject="s", text="t")
    BlobStore("aws", "s3://my-bucket").put("a", "x")
    assert calls == []


class OneSecret:
    def __init__(self, value):
        self.value = value

    def get(self, name):
        return self.value

    def get_many(self, names):
        return dict.fromkeys(names, self.value)


def test_secret_registry_receives_service_region_and_key():
    seen = []
    register_secret_driver("aws", "secretsmanager", lambda *args: seen.append(args) or OneSecret("registered"))
    store = SecretStore("aws", service="secretsmanager", region="eu-west-1", kms_key="key")
    assert store.path("/app").get("RG_TOKEN") == "registered"
    assert store.path("/app").get("RG_TOKEN") == "registered"
    assert seen == [("secretsmanager", "eu-west-1", "key")]


def test_secret_registry_is_per_service():
    from cloudgear.drivers.ssm import SsmSecretDriver

    register_secret_driver("aws", "secretsmanager", lambda *args: OneSecret("registered"))
    assert isinstance(SecretStore("aws", region="eu-west-1").driver(), SsmSecretDriver)


def test_secret_registry_precedence(monkeypatch):
    from cloudgear.drivers.memory_secrets import MemorySecretDriver

    calls = []
    register_secret_driver("aws", "ssm", lambda *args: calls.append(args) or OneSecret("registered"))
    monkeypatch.setenv("CLOUDGEAR_SECRETS_DRIVER", "memory")
    own = OneSecret("own")
    assert SecretStore("aws", driver=own).driver() is own
    assert isinstance(SecretStore("aws").driver(), MemorySecretDriver)
    assert calls == []


def test_secret_registry_keeps_the_service_list_closed():
    register_secret_driver("aws", "vault", lambda *args: OneSecret("registered"))
    with pytest.raises(ValueError, match="No secret driver"):
        SecretStore("aws", service="vault")


def test_secrets_loader_uses_the_registered_driver(monkeypatch):
    monkeypatch.setenv("RG_LOADED", "")
    monkeypatch.delenv("RG_LOADED")
    register_secret_driver("aws", "ssm", lambda *args: OneSecret("registered"))
    secrets_loader(SecretStore("aws").path("/app").env(["RG_LOADED"]))()
    assert os.environ["RG_LOADED"] == "registered"
