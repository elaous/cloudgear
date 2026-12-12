from __future__ import annotations

import os
import re
from dataclasses import dataclass, field
from typing import Any, Callable, Mapping, Protocol, Union

KeyValue = Union[str, int, float, bytes]
Item = dict[str, Any]

PROVIDERS = ("aws",)
KEY_TYPES = ("string", "number", "binary")
MAX_ITEM_BYTES = 400 * 1024

_factories: dict[str, Callable[[str, "TableSchema", "str | None"], "TableDriver"]] = {}


def register_table_driver(provider: str, factory: Callable[[str, "TableSchema", "str | None"], "TableDriver"]) -> None:
    """factory(table_name, schema, region) makes the driver of a provider."""
    _factories[provider] = factory


_TABLE_NAME = re.compile(r"^[A-Za-z][A-Za-z0-9_-]{0,254}$")
# Excludes the whitespace JavaScript matches, not Python's \s.
_ATTRIBUTE = re.compile(r"[^\t\n\v\f\r \u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000\ufeff.#:\[\]]{1,255}")


@dataclass(frozen=True)
class TableKey:
    partition: KeyValue
    sort: KeyValue | None = None


@dataclass
class QueryResult:
    items: list[Item] = field(default_factory=list)
    next: TableKey | None = None


@dataclass(frozen=True)
class TableSchema:
    partition_key: str
    sort_key: str | None = None


class TableDriver(Protocol):
    def get(self, key: TableKey) -> Item | None: ...

    def put(self, item: Item, if_not_exists: bool) -> bool: ...

    def delete(self, key: TableKey) -> None: ...

    def query(
        self,
        partition: KeyValue,
        sort_begins_with: str | bytes | None,
        limit: int | None,
        descending: bool,
        start_after: TableKey | None,
    ) -> QueryResult: ...


def item_bytes(value: Any) -> int:
    if value is None:
        return 1
    if isinstance(value, bool):
        return 1
    if isinstance(value, str):
        return len(value.encode("utf-8"))
    if isinstance(value, (bytes, bytearray)):
        return len(value)
    if isinstance(value, (int, float)) or type(value).__name__ == "Decimal":
        return 21
    if isinstance(value, (list, tuple, set, frozenset)):
        return sum(item_bytes(v) + 1 for v in value) + 3
    return sum(item_bytes(k) + item_bytes(v) for k, v in value.items()) + 3


def _text(value: Any) -> str:
    if isinstance(value, bytes):
        return "b:" + value.hex()
    if isinstance(value, bool):
        return f"bool:{value}"
    if isinstance(value, (int, float)):
        return f"number:{int(value) if float(value).is_integer() else float(value)!r}"
    return f"str:{value}"


def _check_attribute(what: str, name: str) -> None:
    if not _ATTRIBUTE.fullmatch(name):
        raise ValueError(f'Invalid {what} "{name}"; use 1 to 255 characters without spaces or . # : [ ]')


class Table:
    """A table in the provider's key-value store; cloudgear creates the table, this reads and writes it."""

    def __init__(
        self,
        provider: str,
        name: str,
        *,
        partition_key: str,
        partition_key_type: str | None = None,
        sort_key: str | None = None,
        sort_key_type: str | None = None,
        ttl_attribute: str | None = None,
        region: str | None = None,
        driver: TableDriver | None = None,
    ) -> None:
        if provider not in PROVIDERS:
            raise ValueError(f'Table provider "{provider}" is not supported yet (supported: {", ".join(PROVIDERS)})')
        if not _TABLE_NAME.fullmatch(name):
            raise ValueError(f'Invalid table name "{name}"; start with a letter and use up to 255 letters, digits, "_" or "-"')
        _check_attribute("partition key", partition_key)
        if sort_key is not None:
            _check_attribute("sort key", sort_key)
            if sort_key == partition_key:
                raise ValueError(f'The sort key "{sort_key}" is the partition key')
        elif sort_key_type is not None:
            raise ValueError("sort_key_type needs a sort_key")
        for kind in (partition_key_type, sort_key_type):
            if kind is not None and kind not in KEY_TYPES:
                raise ValueError(f'Unsupported key type "{kind}" (supported: {", ".join(KEY_TYPES)})')
        if ttl_attribute is not None:
            _check_attribute("ttl attribute", ttl_attribute)
            if ttl_attribute in (partition_key, sort_key):
                raise ValueError(f'The ttl attribute "{ttl_attribute}" is a key')
        self.provider = provider
        self.name = name
        self.partition_key = partition_key
        self.partition_key_type = partition_key_type or "string"
        self.sort_key = sort_key
        self.sort_key_type = sort_key_type or "string"
        self.ttl_attribute = ttl_attribute
        self.region = region
        self._driver = driver

    @staticmethod
    def env_var_for(name: str) -> str:
        return "CLOUDGEAR_TABLE_" + re.sub(r"[^A-Z0-9]", "_", name.upper())

    @property
    def table_name(self) -> str:
        env = Table.env_var_for(self.name)
        value = os.environ.get(env)
        if not value:
            raise RuntimeError(f'{env} is not set; cloudgear sets it in deployed functions that use table "{self.name}"')
        return value

    def get(self, key: TableKey) -> Item | None:
        return self._driver_().get(self._checked_key(key))

    def put(self, item: Item, *, if_not_exists: bool = False) -> bool:
        """Returns False, writing nothing, when if_not_exists is set and the key is taken."""
        self._checked_key(self._key_of(item))
        size = item_bytes(item)
        if size > MAX_ITEM_BYTES:
            raise ValueError(f"The item is {size} bytes; a table item is at most {MAX_ITEM_BYTES}")
        return self._driver_().put(item, if_not_exists)

    def delete(self, key: TableKey) -> None:
        self._driver_().delete(self._checked_key(key))

    def query(
        self,
        partition: KeyValue,
        *,
        sort_begins_with: str | bytes | None = None,
        limit: int | None = None,
        descending: bool = False,
        start_after: TableKey | None = None,
    ) -> QueryResult:
        self._assert_key_value("partition", partition)
        if sort_begins_with is not None and self.sort_key is None:
            raise ValueError(f'Table "{self.name}" has no sort key')
        if limit is not None and (isinstance(limit, bool) or not isinstance(limit, int) or limit < 1):
            raise ValueError(f"Invalid limit {limit}; use a whole number from 1")
        if sort_begins_with is not None and self.sort_key_type == "number":
            raise ValueError(f'sort_begins_with needs a string or binary sort key; "{self.sort_key}" is a number')
        if sort_begins_with is not None and isinstance(sort_begins_with, bytes) != (self.sort_key_type == "binary"):
            raise ValueError(f'sort_begins_with must be {"bytes" if self.sort_key_type == "binary" else "a string"} for the {self.sort_key_type} sort key "{self.sort_key}"')
        if start_after is not None:
            self._checked_key(start_after)
            if _text(start_after.partition) != _text(partition):
                raise ValueError("start_after is in another partition than the query")
        return self._driver_().query(partition, sort_begins_with, limit, descending, start_after)

    def _key_of(self, item: Mapping[str, Any]) -> TableKey:
        sort = item.get(self.sort_key) if self.sort_key else None
        return TableKey(item.get(self.partition_key), sort)  # type: ignore[arg-type]

    def _checked_key(self, key: TableKey) -> TableKey:
        self._assert_key_value("partition", key.partition)
        if self.sort_key is not None:
            self._assert_key_value("sort", key.sort)
        elif key.sort is not None:
            raise ValueError(f'Table "{self.name}" has no sort key')
        return key

    def _assert_key_value(self, which: str, value: Any) -> None:
        kind = self.partition_key_type if which == "partition" else self.sort_key_type
        if kind == "string":
            ok = isinstance(value, str) and len(value) > 0
        elif kind == "number":
            ok = isinstance(value, (int, float)) and not isinstance(value, bool) and value == value and value not in (float("inf"), float("-inf"))
        else:
            ok = isinstance(value, bytes) and len(value) > 0
        if not ok:
            article = " finite number" if kind == "number" else " non-empty binary value" if kind == "binary" else " non-empty string"
            raise ValueError(f'The {which} key of table "{self.name}" must be a{article}')

    def _driver_(self) -> TableDriver:
        if self._driver is None:
            schema = TableSchema(self.partition_key, self.sort_key)
            if os.environ.get("CLOUDGEAR_TABLE_DRIVER") == "memory":
                from .drivers.memory import MemoryTableDriver

                self._driver = MemoryTableDriver(self.table_name, schema)
            elif self.provider in _factories:
                self._driver = _factories[self.provider](self.table_name, schema, self.region)
            else:
                from .drivers.dynamodb import DynamoDbTableDriver

                self._driver = DynamoDbTableDriver(self.table_name, schema, self.region)
        return self._driver
