import re

from conformance_support import load, run

from cloudgear.table import Table, TableKey

CASES = load("table")


class Noop:
    def get(self, key):
        return None

    def put(self, item, if_not_exists):
        return True

    def delete(self, key):
        return None

    def query(self, partition, sort_begins_with, limit, descending, start_after):
        return None


def snake(name):
    return re.sub(r"[A-Z]", lambda m: "_" + m.group().lower(), name)


def options_of(case):
    skip = {"provider", "name", "out", "error"}
    return {snake(k): v for k, v in case.items() if k not in skip}


def key_of(value):
    return TableKey(value["partition"], value.get("sort"))


def test_declaration():
    for c in CASES["declaration"]:
        run(c, Table, c["provider"], c["name"], **options_of(c))


def test_env_var():
    for c in CASES["envVar"]:
        assert Table.env_var_for(c["in"]) == c["out"]


def _table_name(table):
    return table.table_name


def test_table_name(monkeypatch):
    for c in CASES["tableName"]:
        table = Table("aws", c["name"], partition_key="id")
        if c["env"] is None:
            monkeypatch.delenv(Table.env_var_for(c["name"]), raising=False)
        else:
            monkeypatch.setenv(Table.env_var_for(c["name"]), c["env"])
        got = run(c, _table_name, table)
        if "error" not in c:
            assert got == c["out"]


def test_operation():
    for c in CASES["operation"]:
        table = Table("aws", "orders", driver=Noop(), **options_of(c["schema"]))
        op = c["op"]
        if op in ("get", "delete"):
            run(c, getattr(table, op), key_of(c["key"]))
        elif op == "put":
            run(c, table.put, c["item"])
        else:
            kwargs = {}
            if "sortBeginsWith" in c:
                kwargs["sort_begins_with"] = c["sortBeginsWith"]
            if "limit" in c:
                kwargs["limit"] = c["limit"]
            if "startAfter" in c:
                kwargs["start_after"] = key_of(c["startAfter"])
            run(c, table.query, c["partition"], **kwargs)
