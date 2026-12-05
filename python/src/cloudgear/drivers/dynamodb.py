from __future__ import annotations

from decimal import Decimal
from typing import Any

from ..table import Item, KeyValue, QueryResult, TableKey, TableSchema


def _to_dynamo(value: Any) -> Any:
    if isinstance(value, bool):
        return value
    if isinstance(value, float):
        return Decimal(repr(value))
    if isinstance(value, bytes):
        return value
    if isinstance(value, dict):
        return {k: _to_dynamo(v) for k, v in value.items() if v is not None}
    if isinstance(value, (list, tuple)):
        return [_to_dynamo(v) for v in value]
    if isinstance(value, (set, frozenset)):
        return {_to_dynamo(v) for v in value}
    return value


def _from_dynamo(value: Any) -> Any:
    if isinstance(value, Decimal):
        return int(value) if value == value.to_integral_value() else float(value)
    if hasattr(value, "value") and type(value).__name__ == "Binary":
        return bytes(value.value)
    if isinstance(value, dict):
        return {k: _from_dynamo(v) for k, v in value.items()}
    if isinstance(value, list):
        return [_from_dynamo(v) for v in value]
    if isinstance(value, set):
        return {_from_dynamo(v) for v in value}
    return value


class DynamoDbTableDriver:
    def __init__(self, table_name: str, schema: TableSchema, region: str | None = None, table: Any = None) -> None:
        self._schema = schema
        if table is None:
            import boto3

            resource = boto3.resource("dynamodb", **({"region_name": region} if region else {}))
            table = resource.Table(table_name)
        self._table = table

    def _key(self, key: TableKey) -> Item:
        out: Item = {self._schema.partition_key: _to_dynamo(key.partition)}
        if self._schema.sort_key:
            out[self._schema.sort_key] = _to_dynamo(key.sort)
        return out

    def _key_from_item(self, item: Item) -> TableKey:
        sort = _from_dynamo(item[self._schema.sort_key]) if self._schema.sort_key else None
        return TableKey(_from_dynamo(item[self._schema.partition_key]), sort)

    def get(self, key: TableKey) -> Item | None:
        out = self._table.get_item(Key=self._key(key), ConsistentRead=True)
        item = out.get("Item")
        return _from_dynamo(item) if item is not None else None

    def put(self, item: Item, if_not_exists: bool) -> bool:
        args: dict[str, Any] = {"Item": _to_dynamo(item)}
        if if_not_exists:
            args["ConditionExpression"] = "attribute_not_exists(#pk)"
            args["ExpressionAttributeNames"] = {"#pk": self._schema.partition_key}
        try:
            self._table.put_item(**args)
        except Exception as error:
            code = getattr(error, "response", {}).get("Error", {}).get("Code")
            if if_not_exists and code == "ConditionalCheckFailedException":
                return False
            raise
        return True

    def delete(self, key: TableKey) -> None:
        self._table.delete_item(Key=self._key(key))

    def query(self, partition: KeyValue, sort_begins_with: str | bytes | None, limit: int | None, descending: bool, start_after: TableKey | None) -> QueryResult:
        names = {"#pk": self._schema.partition_key}
        values: dict[str, Any] = {":pk": _to_dynamo(partition)}
        condition = "#pk = :pk"
        if sort_begins_with is not None and self._schema.sort_key:
            names["#sk"] = self._schema.sort_key
            values[":prefix"] = sort_begins_with
            condition += " AND begins_with(#sk, :prefix)"
        args: dict[str, Any] = {
            "KeyConditionExpression": condition,
            "ExpressionAttributeNames": names,
            "ExpressionAttributeValues": values,
            "ConsistentRead": True,
            "ScanIndexForward": not descending,
        }
        if limit is not None:
            args["Limit"] = limit
        if start_after is not None:
            args["ExclusiveStartKey"] = self._key(start_after)
        out = self._table.query(**args)
        last = out.get("LastEvaluatedKey")
        return QueryResult([_from_dynamo(i) for i in out.get("Items", [])], self._key_from_item(last) if last else None)
