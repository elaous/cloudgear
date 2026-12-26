# Drivers

A driver is the provider behind a runtime client. You can replace a built-in driver, or add one for a provider that has
none, by registering a factory before the first use of the client. In Python, the secrets, table, events and mail
clients accept only `aws`, and a secret store only the services `ssm` and `secretsmanager`.

## Registering a driver

| Kind | TypeScript | Go | Python |
| --- | --- | --- | --- |
| Blob | `registerBlobDriver` | `blob.Register` | `blob.register_blob_driver` |
| Secrets | `registerSecretDriver` | `secrets.Register` | `secrets.register_secret_driver` |
| Table | `registerTableDriver` | `table.Register` | `table.register_table_driver` |
| DNS | `registerDnsDriver` | `dns.RegisterDriver` | `dns.register_dns_driver` |
| Events | `registerEventDriver` | `events.Register` | `events.register_event_driver` |
| Mail | `registerMailDriver` | `mail.Register` | `mail.register_mail_driver` |
| Certificates | `registerCertDriver` | `cdn.RegisterCertDriver` | `cdn.register_cert_driver` |
| CDN | `registerCdnDriver` | `cdn.RegisterDriver` | `cdn.register_cdn_driver` |

Each function takes the provider and a factory; the secrets ones take the provider, the service and a factory. A client
uses the first of these that applies: the driver passed to its constructor, the memory driver when
`CLOUDGEAR_<KIND>_DRIVER=memory` is set, the registered driver, the built-in driver.

## Testing a driver

The driver suite holds the behaviour that every blob, secrets, table and DNS driver MUST have. The scenarios are the
same in the three languages and ship with each library, so you can run them against your own driver:

```ts
import { test } from "bun:test";
import { blobDriverSuite } from "@cloudgear/driver-suite";

for (const scenario of blobDriverSuite(() => new MyBlobDriver("test-bucket"))) test(scenario.name, scenario.run);
```

```go
import "github.com/elaous/cloudgear/go/driversuite"

func TestMyDriver(t *testing.T) { driversuite.Blob(t, NewMyDriver("test-bucket")) }
```

```python
import pytest
from cloudgear.driver_suite import blob_driver_suite

@pytest.mark.parametrize("scenario", blob_driver_suite(lambda: MyBlobDriver("test-bucket")), ids=lambda s: s.name)
def test_my_driver(scenario):
    scenario.run()
```

| Kind | TypeScript | Go | Python |
| --- | --- | --- | --- |
| Blob | `blobDriverSuite(create)` | `driversuite.Blob(t, driver)` | `blob_driver_suite(create)` |
| Secrets | `secretDriverSuite(create)` | `driversuite.Secrets(t, driver)` | `secret_driver_suite(create)` |
| Table | `tableDriverSuite(create)` | `driversuite.Table(t, driver)` | `table_driver_suite(create)` |
| DNS | `dnsDriverSuite(zone, create)` | `driversuite.DNS(t, zone, driver)` | `dns_driver_suite(zone, create)` |

- `create` makes the driver and is called once per scenario.
- The table driver MUST use the schema `TABLE_SUITE_SCHEMA` (`driversuite.TableSchema()` in Go): string keys `pk` and `sk`.
- Every run uses new names that start with `cgsuite-`, so the suite MAY repeat on a store that keeps its data. It does
  not clean up, so you SHOULD give it a bucket, table or zone made for tests.
- The secrets suite leaves 8 secrets per run, which the driver cannot delete. You SHOULD run it in a test account or
  region.
- Reads MUST see earlier writes at once; a store that is only eventually consistent MAY fail, such as listing in AWS
  Secrets Manager.
- Listings longer than one page are not covered.
- Events, mail, certificates and CDNs have no suite, because their drivers have no write whose result can be read back.
- `TXT` and `CNAME` records are left out: providers differ in the quotes and the trailing dot they return.
