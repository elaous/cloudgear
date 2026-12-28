# Budgets in plan and apply: plan

Plan only: nothing here is built. It builds on [`cloudgear cost`](cost.md).

## Goal

`plan` SHOULD show the monthly estimate and what a change adds to it. `apply` MUST refuse a change that
raises the estimate past the limit.

## Cost file

The file is named after the config, as the graph file is: `cloudgear.cost.prototxt` for `cloudgear.prototxt`.

```
budget { env: "prod" warn_usd: 400 limit_usd: 500 }
usage { function: "foo" requests_per_month: 2000000 duration_ms: 120 }
```

- `env` matches `--env`. A budget without `env` applies when no other one matches. When the file has
  budgets and none matches, `plan` MUST say so and `apply` MUST fail.
- `limit_usd` is required and `warn_usd` is optional.
- These MUST fail `plan` and `apply`: a file that does not parse, an unknown function name, two budgets for
  one `env`, two usage rows for one function, a negative number, and `warn_usd` above `limit_usd`.
- With the file, a missing graph file, or one that lacks a function, MUST fail and ask for `generate`.
- `generate` MUST NOT read the file.
- Without it, `plan` and `apply` MUST behave as they do now and leave any saved baseline as it is.

## Usage

Usage is per function, the unit `cloudgear cost` prices.

- A function's requests per month are its schedules' run count plus `requests_per_month`.
- A function with neither counts as zero and MUST be named in the output.
- `duration_ms` defaults to 100, as in `cloudgear cost`.

## Estimate

Fixed monthly total, plus each function's requests times its price per million invocations.

```
monthly estimate  $412 -> $438 (+6%)  limit $500  ok  (3 items not priced)
```

## Baseline

A completed `apply`, including one with no changes, MUST save a cost baseline in state: what each fixed
resource and function was priced from (settings, triggers, call counts, usage numbers) and the `--env` name.

- `plan` MUST price the baseline and the new config with the same price book and the current usage numbers,
  so a price or usage edit alone is not a change.
- A function that is gone from the config keeps the usage numbers saved in the baseline.
- A failed `apply` keeps the earlier baseline. `destroy` MUST clear it.
- When `--env` is omitted, the saved name applies. A different name MUST fail.
- With no baseline and nothing deployed, the whole estimate counts as added.
- With no baseline over deployed resources, `apply` MUST warn, not refuse, and save one.

## Over the limit

- Past `warn_usd`, the summary line MUST say so.
- `apply` MUST refuse when the change raises the estimate and the result is over `limit_usd`.
  `--auto-approve` MUST NOT skip this. `destroy` is never checked.
- Approving means raising `limit_usd` in the cost file. There is no second identity and no override flag.
  A team SHOULD give the file its own CODEOWNERS entry.

## Limits of the check

These are not priced: S3, DynamoDB and ECR storage, data transfer, CDN storage, logs, resources outside AWS
and uncounted accesses. Free tiers and discounts are not applied, other regions are priced as us-east-1,
and a call in a loop counts once per call site. The limit is not a spending cap.

## Questions from the design

| Question | Decision |
| --- | --- |
| Who approves a budget change when one person does everything? | Raising the limit in the cost file |
| Usage per route or per resource? | Per function |
| Infracost's terms of service | Not read; budgets use the built-in price book |

## Build order

1. Read the cost file and add the monthly total to `cloudgear cost`.
2. Show the summary line in `plan` and save the baseline on `apply`.
3. Refuse over-limit changes in `apply`.
