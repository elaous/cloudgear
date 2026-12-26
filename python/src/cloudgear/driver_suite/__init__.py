"""The behaviour every blob, secret, table and DNS driver shares, as scenarios to run against a driver."""

from __future__ import annotations

import json
import uuid
from dataclasses import dataclass, field
from importlib.resources import files
from typing import Any, Callable

from ..blob import BlobDriver
from ..dns import DnsDriver, Record
from ..secrets import SecretDriver
from ..table import TableDriver, TableKey, TableSchema

TABLE_SUITE_SCHEMA = TableSchema("pk", "sk")
"""The driver given to table_driver_suite uses this schema."""

Step = dict[str, Any]


@dataclass(frozen=True)
class DriverScenario:
    name: str
    run: Callable[[], None] = field(repr=False)
    """Raises AssertionError at the first step whose result differs."""


def _same(got: Any, want: Any) -> bool:
    # True == 1 in Python.
    if isinstance(got, bool) or isinstance(want, bool):
        return got is want
    if isinstance(got, dict) and isinstance(want, dict):
        return got.keys() == want.keys() and all(_same(got[k], want[k]) for k in want)
    if isinstance(got, list) and isinstance(want, list):
        return len(got) == len(want) and all(map(_same, got, want))
    return bool(got == want)


def _suite(kind: str, create: Callable[[], Any], perform: Callable[[Any, Step], Any], zone: str = "") -> list[DriverScenario]:
    def scenario(name: str, steps: list[Step]) -> DriverScenario:
        def run() -> None:
            # Keys unique to each run repeat on persistent stores.
            token = f"cgsuite-{uuid.uuid4().hex[:12]}"
            driver = create()
            for index, step in enumerate(json.loads(json.dumps(steps).replace("{run}", token).replace("{zone}", zone)), 1):
                got = perform(driver, step)
                if "out" in step and not _same(got, step["out"]):
                    raise AssertionError(f'{kind} driver, "{name}", step {index} ({step["op"]}): expected {step["out"]!r}, got {got!r}')

        return DriverScenario(name, run)

    shared = json.loads(files(__name__).joinpath("drivers.json").read_text(encoding="utf-8"))
    return [scenario(case["name"], case["steps"]) for case in shared[kind]]


def _unknown(step: Step) -> ValueError:
    return ValueError(f'Unknown step "{step["op"]}"')


def _bytes(body: Any) -> bytes:
    return body.encode("utf-8") if isinstance(body, str) else bytes.fromhex(body["$hex"])


def _blob(driver: BlobDriver, step: Step) -> Any:
    op = step["op"]
    if op == "put":
        return driver.put(step["key"], _bytes(step["data"]), None)
    if op == "get":
        data = driver.get(step["key"])
        if data is None:
            return None
        return step["out"] if step["out"] is not None and _bytes(step["out"]) == data else {"$hex": data.hex()}
    if op == "exists":
        return driver.exists(step["key"])
    if op == "delete":
        return driver.delete(step["key"])
    if op == "list":
        return driver.list(step["prefix"])
    raise _unknown(step)


def _secrets(driver: SecretDriver, step: Step) -> Any:
    op = step["op"]
    if op == "put":
        return driver.put(step["name"], step["value"])
    if op == "get":
        return driver.get(step["name"])
    if op == "getMany":
        return driver.get_many(step["names"])
    if op == "list":
        return driver.list(step["prefix"])
    if op == "names":
        return driver.names(step["prefix"])
    raise _unknown(step)


def _table(driver: TableDriver, step: Step) -> Any:
    op = step["op"]
    if op == "put":
        return driver.put(step["item"], step.get("ifNotExists", False))
    if op == "get":
        return driver.get(TableKey(**step["key"]))
    if op == "delete":
        return driver.delete(TableKey(**step["key"]))
    if op == "query":
        query = step["input"]
        after = query.get("startAfter")
        page = driver.query(query["partition"], query.get("sortBeginsWith"), query.get("limit"), query.get("descending", False), TableKey(**after) if after else None)
        return {"items": page.items, "next": {"partition": page.next.partition, "sort": page.next.sort} if page.next else None}
    raise _unknown(step)


def _dns(driver: DnsDriver, step: Step) -> Any:
    op = step["op"]
    if op == "upsert":
        return driver.upsert(Record(**step["record"]))
    if op == "get":
        record = driver.get(step["name"], step["type"])
        # Providers may return the values in any order.
        return record and {"name": record.name, "type": record.type, "values": sorted(record.values), "ttl": record.ttl}
    if op == "remove":
        return driver.remove(step["name"], step["type"])
    raise _unknown(step)


def blob_driver_suite(create: Callable[[], BlobDriver]) -> list[DriverScenario]:
    return _suite("blob", create, _blob)


def secret_driver_suite(create: Callable[[], SecretDriver]) -> list[DriverScenario]:
    return _suite("secrets", create, _secrets)


def table_driver_suite(create: Callable[[], TableDriver]) -> list[DriverScenario]:
    return _suite("table", create, _table)


def dns_driver_suite(zone: str, create: Callable[[], DnsDriver]) -> list[DriverScenario]:
    return _suite("dns", create, _dns, zone)
