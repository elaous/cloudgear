# Cost estimates

`cloudgear cost` prices the config that `generate` wrote. It reads `cloudgear.prototxt` and
`cloudgear.graph.json`, needs no AWS credentials, makes no network calls and prints JSON.

```sh
cloudgear generate main.ts
cloudgear cost                      # assumes each invocation runs 100 ms
cloudgear cost --duration-ms 250
cloudgear cost --prices prices.json # your own price book
```

## What it prints

| Field | Meaning |
| --- | --- |
| `fixedMonthly`, `fixedMonthlyTotal` | Resources billed whatever the traffic: cache nodes, instances and their disk, RDS, Kinesis shards or streams, hosted zones, Secrets Manager secrets. A month is 730 hours |
| `perMillionInvocations` | For each function: API requests (HTTP API or CloudFront, with its function for method routing), Lambda requests and compute, and the store, table and secret calls in its code |
| `loops` | Calls inside loops. They are priced once per call site, so a loop costs more than shown |
| `uncounted` | Access that no call count covers: a store passed as a value or granted, bus publishes, mail, untracked tables, prebuilt zips |
| `countsAllCallSites` | One Go or Python artifact serves several triggers, so each invocation is priced with every call site in it |
| `notPriced` | What depends on data or traffic (storage, data transfer, CDN), dry resources and everything outside AWS |

## How calls are counted

Each call site counts once per invocation, whichever branch it sits in. The estimate is therefore high for code
that skips calls and low for code that repeats them; `loops` and `uncounted` name the latter.

S3 `put` and `list` are priced as write requests, `get`, `getText`, `getJson` and `exists` as read requests, and
`delete` is free. A table `get` or `query` is one read unit (items up to 4 KB), `put` or `delete` one write unit
(items up to 1 KB). A secret read from SSM is one KMS decrypt, from Secrets Manager one API request. A `get` of a
secret bound to the environment under its own name, or by a whole-path binding, reads the environment and is free.
The cold-start load of those bindings is not priced.

Free tiers, discounts, savings plans, log ingestion and data transfer are not applied.

## Price book

The built-in book holds AWS us-east-1 list prices, dated by its `effective` field. `bun scripts/price-book.ts`
rebuilds `cli/internal/cost/prices/aws-us-east-1.json` from the public AWS Price List API, so a price change shows
up as a diff. A book passed with `--prices` MUST have `region`, `effective` and every key of the built-in one.
A config that uses another region is still priced from the book, with a warning. A config that names no region
is checked against `--region`, `AWS_REGION` and `AWS_DEFAULT_REGION`, as `apply` resolves it.

## cloudgear.graph.json

`generate` writes this file next to the config. For each function it holds `calls` (`kind`, `resource`,
`operation`, `count` of call sites, `inLoop` sites that repeat and their `loopSites`) and `uncounted`, the
accesses with no count. `version` changes when the shape does.
