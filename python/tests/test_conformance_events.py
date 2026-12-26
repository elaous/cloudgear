from conformance_support import load, run

from cloudgear.events import (
    EventBus,
    check_bus_name,
    check_event_source,
    check_event_type,
)

CASES = load("events")


class Recording:
    def __init__(self):
        self.events = []

    def publish(self, event):
        self.events.append(event)
        return "id-1"


def test_names():
    for table, check in (("busName", check_bus_name), ("eventType", check_event_type), ("eventSource", check_event_source)):
        for c in CASES[table]:
            got = run(c, check, c["in"])
            if "error" not in c:
                assert got == c["out"] == c["in"]


def test_publish_checks_names():
    for c in CASES["eventType"]:
        run(c, EventBus("aws", driver=Recording()).publish, c["in"])
    for c in CASES["eventSource"]:
        run(c, EventBus("aws", driver=Recording()).publish, "t", source=c["in"])


def test_bus():
    for c in CASES["bus"]:
        run(c, EventBus, c["provider"], **({"name": c["name"]} if "name" in c else {}))


def test_env_var():
    for c in CASES["envVar"]:
        assert EventBus.env_var_for(c["in"]) == c["out"]


def test_location(monkeypatch):
    for c in CASES["location"]:
        bus = EventBus("aws", **({"name": c["name"]} if "name" in c else {}))
        if "env" in c:
            monkeypatch.setenv(EventBus.env_var_for(bus.name), c["env"])
        else:
            monkeypatch.delenv(EventBus.env_var_for(bus.name), raising=False)
        assert bus.location == c["out"]


def test_publish():
    for c in CASES["publish"]:
        driver = Recording()
        bus = EventBus("aws", driver=driver)
        got = run(c, bus.publish, c["type"], c.get("detail"), **({"source": c["source"]} if "source" in c else {}))
        if "error" in c:
            assert not driver.events
            continue
        assert got == "id-1" and len(driver.events) == 1
        event = driver.events[0]
        assert event.bus == "default"
        if c["out"] is not True:
            assert {"source": event.source, "type": event.type, "detail": event.detail} == c["out"]
