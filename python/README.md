# cloudgear (Python)

Runtime clients for resources that cloudgear manages. The distribution is `cloudgear`; install `cloudgear[aws]` to use the AWS drivers.

## Table

```python
from cloudgear import Table, TableKey

orders = Table("aws", "orders", partition_key="customer", sort_key="order")

orders.put({"customer": "a", "order": "1", "total": 5}, if_not_exists=True)
orders.get(TableKey("a", "1"))
page = orders.query("a", sort_begins_with="2025-", limit=50)
orders.query("a", limit=50, start_after=page.next)
orders.delete(TableKey("a", "1"))
```

- The functions that use the table get `CLOUDGEAR_TABLE_<NAME>` from the Go CLI; set it yourself to run locally.
- `CLOUDGEAR_TABLE_DRIVER=memory` keeps items in process, for tests.
- Keys, limits, item size and options are checked with the same messages as the TypeScript and Go clients.
- Numbers read back as `int` when whole, otherwise `float`.

```
cd python && pip install -e ".[test]" && pytest
```
