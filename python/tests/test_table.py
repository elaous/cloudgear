import pytest

from cloudgear import Table, TableKey
from cloudgear.drivers.dynamodb import DynamoDbTableDriver
from cloudgear.drivers.memory import reset_memory_tables
from cloudgear.table import TableSchema


@pytest.fixture(autouse=True)
def memory(monkeypatch):
    reset_memory_tables()
    monkeypatch.setenv("CLOUDGEAR_TABLE_DRIVER", "memory")
    monkeypatch.setenv("CLOUDGEAR_TABLE_ORDERS", "app-orders")
    monkeypatch.setenv("CLOUDGEAR_TABLE_COUNTS", "app-counts")


def orders():
    return Table("aws", "orders", partition_key="customer", sort_key="order")


def test_put_get_delete_roundtrip():
    t = orders()
    assert t.put({"customer": "a", "order": "1", "total": 5})
    assert t.get(TableKey("a", "1")) == {"customer": "a", "order": "1", "total": 5}
    t.delete(TableKey("a", "1"))
    assert t.get(TableKey("a", "1")) is None


def test_if_not_exists_keeps_the_first_item():
    t = orders()
    assert t.put({"customer": "a", "order": "1", "v": 1}, if_not_exists=True)
    assert not t.put({"customer": "a", "order": "1", "v": 2}, if_not_exists=True)
    assert t.get(TableKey("a", "1"))["v"] == 1


def test_items_are_copied():
    t = orders()
    item = {"customer": "a", "order": "1", "tags": ["x"]}
    t.put(item)
    item["tags"].append("y")
    got = t.get(TableKey("a", "1"))
    got["tags"].append("z")
    assert t.get(TableKey("a", "1"))["tags"] == ["x"]


def test_query_orders_prefixes_and_pages():
    t = orders()
    for n in ("a1", "a2", "b1", "a3"):
        t.put({"customer": "c", "order": n})
    t.put({"customer": "other", "order": "a9"})
    assert [i["order"] for i in t.query("c").items] == ["a1", "a2", "a3", "b1"]
    assert [i["order"] for i in t.query("c", descending=True).items] == ["b1", "a3", "a2", "a1"]
    assert [i["order"] for i in t.query("c", sort_begins_with="a").items] == ["a1", "a2", "a3"]
    first = t.query("c", limit=2)
    assert [i["order"] for i in first.items] == ["a1", "a2"] and first.next == TableKey("c", "a2")
    second = t.query("c", limit=2, start_after=first.next)
    assert [i["order"] for i in second.items] == ["a3", "b1"]
    assert t.query("c", limit=10).next is None


def test_number_sort_key_orders_numerically():
    t = Table("aws", "orders", partition_key="p", sort_key="n", sort_key_type="number")
    for n in (10, 9, 100):
        t.put({"p": "x", "n": n})
    assert [i["n"] for i in t.query("x").items] == [9, 10, 100]
    with pytest.raises(ValueError, match="sort_begins_with needs"):
        t.query("x", sort_begins_with="1")


def test_table_without_sort_key():
    t = Table("aws", "counts", partition_key="id")
    t.put({"id": "a", "n": 1})
    assert t.get(TableKey("a"))["n"] == 1
    with pytest.raises(ValueError, match="has no sort key"):
        t.get(TableKey("a", "x"))


@pytest.mark.parametrize(
    "kwargs,match",
    [
        ({"partition_key": "id", "sort_key": ""}, "Invalid sort key"),
        ({"partition_key": "id", "ttl_attribute": "id"}, "is a key"),
        ({"partition_key": "id", "sort_key": "id"}, "is the partition key"),
        ({"partition_key": "id", "sort_key_type": "number"}, "needs a sort_key"),
        ({"partition_key": "id", "partition_key_type": "date"}, "Unsupported key type"),
        ({"partition_key": "id", "partition_key_type": int}, "Unsupported key type"),
    ],
)
def test_declaration_is_checked(kwargs, match):
    with pytest.raises(ValueError, match=match):
        Table("aws", "t", **kwargs)


def test_names_and_providers_are_checked():
    with pytest.raises(ValueError, match="Invalid table name"):
        Table("aws", "1t", partition_key="id")
    with pytest.raises(ValueError, match="not supported yet"):
        Table("gcp", "t", partition_key="id")


def test_keys_values_and_sizes_are_checked():
    t = orders()
    with pytest.raises(ValueError, match="partition key"):
        t.put({"order": "1"})
    with pytest.raises(ValueError, match="at most"):
        t.put({"customer": "a", "order": "1", "blob": "x" * 500_000})
    with pytest.raises(ValueError, match="another partition"):
        t.query("a", start_after=TableKey("b", "1"))
    with pytest.raises(ValueError, match="Invalid limit"):
        t.query("a", limit=0)


def test_table_name_comes_from_the_environment(monkeypatch):
    monkeypatch.delenv("CLOUDGEAR_TABLE_ORDERS")
    with pytest.raises(RuntimeError, match="CLOUDGEAR_TABLE_ORDERS is not set"):
        orders().get(TableKey("a", "1"))
    assert Table.env_var_for("my-table") == "CLOUDGEAR_TABLE_MY_TABLE"


class FakeBoto:
    class ClientError(Exception):
        response = {"Error": {"Code": "ConditionalCheckFailedException"}}

    def __init__(self):
        self.calls = []
        self.items = {}

    def put_item(self, **args):
        self.calls.append(("put", args))
        if "ConditionExpression" in args and args["Item"]["id"] in self.items:
            raise self.ClientError()
        self.items[args["Item"]["id"]] = args["Item"]

    def get_item(self, **args):
        self.calls.append(("get", args))
        return {"Item": self.items[args["Key"]["id"]]} if args["Key"]["id"] in self.items else {}

    def delete_item(self, **args):
        self.calls.append(("delete", args))

    def query(self, **args):
        self.calls.append(("query", args))
        return {"Items": [], "LastEvaluatedKey": {"id": "z", "n": 3}}


def test_dynamodb_driver_requests():
    from decimal import Decimal

    fake = FakeBoto()
    d = DynamoDbTableDriver("app-t", TableSchema("id", "n"), table=fake)
    assert d.put({"id": "a", "n": 1, "price": 1.5, "skip": None}, True)
    assert not d.put({"id": "a", "n": 1}, True)
    assert fake.calls[0][1]["Item"] == {"id": "a", "n": 1, "price": Decimal("1.5"), "skip": None}
    assert fake.calls[1][1]["ConditionExpression"] == "attribute_not_exists(#pk)"
    assert d.get(TableKey("a", 1)) is not None
    assert fake.calls[2][1]["ConsistentRead"] is True
    out = d.query("a", "p", 5, True, TableKey("a", 1))
    args = fake.calls[-1][1]
    assert args["KeyConditionExpression"] == "#pk = :pk AND begins_with(#sk, :prefix)"
    assert args["ScanIndexForward"] is False and args["Limit"] == 5 and args["ExclusiveStartKey"] == {"id": "a", "n": 1}
    assert out.next == TableKey("z", 3)


def test_names_reject_a_trailing_newline():
    with pytest.raises(ValueError, match="Invalid table name"):
        Table("aws", "orders\n", partition_key="id")
    with pytest.raises(ValueError, match="Invalid partition key"):
        Table("aws", "t", partition_key="id\n")


def test_equal_numbers_are_the_same_key():
    t = Table("aws", "counts", partition_key="id", partition_key_type="number")
    t.put({"id": 1, "n": 1})
    assert t.get(TableKey(1.0))["n"] == 1
    assert len(t.query(1.0).items) == 1


def test_binary_sort_keys_take_a_bytes_prefix():
    t = Table("aws", "orders", partition_key="p", sort_key="s", sort_key_type="binary")
    t.put({"p": "a", "s": b"ab"})
    t.put({"p": "a", "s": b"b"})
    assert [i["s"] for i in t.query("a", sort_begins_with=b"a").items] == [b"ab"]
    with pytest.raises(ValueError, match="must be bytes"):
        t.query("a", sort_begins_with="a")


def test_nested_none_is_kept():
    t = orders()
    t.put({"customer": "a", "order": "1", "n": {"x": None, "y": 1}})
    assert t.get(TableKey("a", "1"))["n"] == {"x": None, "y": 1}
