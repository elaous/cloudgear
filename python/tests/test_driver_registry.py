import pytest

from cloudgear import blob, cache, events, mail, table
from cloudgear.blob import BlobStore
from cloudgear.cache import Cache
from cloudgear.events import EventBus, register_event_driver
from cloudgear.mail import Mailer, register_mail_driver
from cloudgear.table import Table, register_table_driver


@pytest.fixture(autouse=True)
def clean(monkeypatch):
    for name in ("TABLE", "MAIL", "EVENTS", "BLOB"):
        monkeypatch.delenv(f"CLOUDGEAR_{name}_DRIVER", raising=False)
    saved = [dict(m._factories) for m in (table, mail, events, blob)]
    yield
    for module, factories in zip((table, mail, events, blob), saved):
        module._factories.clear()
        module._factories.update(factories)


def test_blob_unknown_provider_error_mentions_register():
    store = BlobStore("aws", "s3://my-bucket")
    store.provider = "nope"
    with pytest.raises(ValueError, match="register one with register_blob_driver"):
        store._driver_()


def test_mail_registry():
    from cloudgear.drivers.memory_mail import MemoryMailDriver

    calls = []
    register_mail_driver("aws", lambda region: calls.append(region) or MemoryMailDriver())
    mailer = Mailer("aws", "example.com", region="eu-west-1")
    mailer.send(to="a@example.com", subject="s", text="t")
    assert calls == ["eu-west-1"]


def test_events_registry():
    from cloudgear.drivers.memory_events import MemoryEventDriver

    calls = []
    register_event_driver("aws", lambda region: calls.append(region) or MemoryEventDriver())
    EventBus("aws", name="orders", region="eu-west-1").publish("order.created", {"a": 1})
    assert calls == ["eu-west-1"]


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
