import pytest

from cloudgear import Cache, EventBus
from cloudgear.drivers.eventbridge import EventBridgeDriver
from cloudgear.drivers.memory_events import memory_events, reset_memory_events


@pytest.fixture(autouse=True)
def memory(monkeypatch):
    reset_memory_events()
    monkeypatch.setenv("CLOUDGEAR_EVENTS_DRIVER", "memory")


def test_publish_records_the_event(monkeypatch):
    bus = EventBus("aws", name="orders")
    monkeypatch.setenv("CLOUDGEAR_EVENTBUS_ORDERS", "app-orders")
    assert bus.publish("order.created", {"n": 1}) == "memory-1"
    assert bus.publish("x", source="shop") == "memory-2"
    (_, first), (_, second) = memory_events()
    assert (first.bus, first.source, first.type, first.detail) == ("app-orders", "cloudgear", "order.created", '{"n":1}')
    assert (second.source, second.detail) == ("shop", "null")


def test_default_bus():
    assert EventBus("aws").location == "default"


@pytest.mark.parametrize(
    "call,match",
    [
        (lambda b: b.publish("bad!"), "Invalid event type"),
        (lambda b: b.publish("t", source="aws.s3"), "reserved"),
        (lambda b: b.publish("t", object()), "not JSON"),
        (lambda b: b.publish("t", "x" * 250_000), "over 250000"),
        (lambda b: b.publish("t\n"), "Invalid event type"),
    ],
)
def test_publish_is_checked(call, match):
    with pytest.raises(ValueError, match=match):
        call(EventBus("aws"))


def test_bus_declaration_is_checked():
    with pytest.raises(ValueError, match="omit the name"):
        EventBus("aws", name="default")
    with pytest.raises(ValueError, match="Invalid bus name"):
        EventBus("aws", name="a b")
    with pytest.raises(ValueError, match="not supported yet"):
        EventBus("gcp")


class FakeEvents:
    def __init__(self, out):
        self.out, self.args = out, None

    def put_events(self, **args):
        self.args = args
        return self.out


def test_eventbridge_request():
    fake = FakeEvents({"Entries": [{"EventId": "e-1"}]})
    bus = EventBus("aws", driver=EventBridgeDriver(client=fake))
    assert bus.publish("t", [1]) == "e-1"
    assert fake.args["Entries"] == [{"EventBusName": "default", "Source": "cloudgear", "DetailType": "t", "Detail": "[1]"}]
    fake.out = {"FailedEntryCount": 1, "Entries": [{"ErrorMessage": "denied"}]}
    with pytest.raises(RuntimeError, match="denied"):
        bus.publish("t")


def test_cache_location(monkeypatch):
    cache = Cache("aws", "sessions")
    monkeypatch.delenv("CLOUDGEAR_CACHE_SESSIONS", raising=False)
    with pytest.raises(RuntimeError, match="CLOUDGEAR_CACHE_SESSIONS is not set"):
        cache.location
    monkeypatch.setenv("CLOUDGEAR_CACHE_SESSIONS", "cache.internal:6379")
    assert (cache.host, cache.port) == ("cache.internal", 6379)
    monkeypatch.setenv("CLOUDGEAR_CACHE_SESSIONS", "nohost")
    with pytest.raises(ValueError, match="expected host:port"):
        cache.port


def test_cache_declaration_is_checked():
    with pytest.raises(ValueError, match="Invalid cache name"):
        Cache("aws", "1c")
    with pytest.raises(ValueError, match="not supported yet"):
        Cache("gcp", "c")
    assert Cache.env_var_for("my-cache") == "CLOUDGEAR_CACHE_MY_CACHE"


def test_detail_must_be_strict_json():
    bus = EventBus("aws")
    with pytest.raises(ValueError, match="not JSON"):
        bus.publish("t", float("nan"))
    with pytest.raises(ValueError, match="not JSON"):
        bus.publish("t", "\ud800")
