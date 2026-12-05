from __future__ import annotations

import copy
from typing import Any

from ..table import Item, KeyValue, QueryResult, TableKey, TableSchema, _text

_stores: dict[str, dict[str, Item]] = {}


def reset_memory_tables() -> None:
    _stores.clear()


def _strip(value: Any) -> Any:
    if isinstance(value, dict):
        return {k: _strip(v) for k, v in value.items() if v is not None}
    if isinstance(value, list):
        return [_strip(v) for v in value]
    return value


def _order(value: KeyValue) -> Any:
    return value if isinstance(value, (int, float)) and not isinstance(value, bool) else (value if isinstance(value, bytes) else value.encode("utf-8"))


class MemoryTableDriver:
    def __init__(self, table_name: str, schema: TableSchema) -> None:
        self._schema = schema
        self._items = _stores.setdefault(table_name, {})

    def _id(self, key: TableKey) -> str:
        return f"{_text(key.partition)}|{_text(key.sort) if self._schema.sort_key else ''}"

    def _key_of(self, item: Item) -> TableKey:
        sort = item[self._schema.sort_key] if self._schema.sort_key else None
        return TableKey(item[self._schema.partition_key], sort)

    def get(self, key: TableKey) -> Item | None:
        item = self._items.get(self._id(key))
        return copy.deepcopy(item) if item is not None else None

    def put(self, item: Item, if_not_exists: bool) -> bool:
        key = self._id(self._key_of(item))
        if if_not_exists and key in self._items:
            return False
        self._items[key] = copy.deepcopy(_strip(item))
        return True

    def delete(self, key: TableKey) -> None:
        self._items.pop(self._id(key), None)

    def query(self, partition: KeyValue, sort_begins_with: str | bytes | None, limit: int | None, descending: bool, start_after: TableKey | None) -> QueryResult:
        pk, sk = self._schema.partition_key, self._schema.sort_key
        rows = [i for i in self._items.values() if _text(i[pk]) == _text(partition)]
        if sk:
            rows.sort(key=lambda i: _order(i[sk]))
            if sort_begins_with is not None:
                rows = [i for i in rows if isinstance(i[sk], type(sort_begins_with)) and i[sk].startswith(sort_begins_with)]
        if descending:
            rows.reverse()
        if start_after is not None and sk:
            after = _order(start_after.sort)  # type: ignore[arg-type]
            rows = [i for i in rows if (_order(i[sk]) < after if descending else _order(i[sk]) > after)]
        page = rows if limit is None else rows[:limit]
        nxt = self._key_of(page[-1]) if limit is not None and len(page) == limit and page else None
        return QueryResult([copy.deepcopy(i) for i in page], nxt)
