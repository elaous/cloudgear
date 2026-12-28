# Budgets in plan and apply: plan

Plan only: nothing here is built. It builds on [`cloudgear cost`](cost.md).

## Goal

`plan` SHOULD show the monthly estimate and what a change adds to it. `apply` MUST refuse a change that
raises the estimate past the limit.

## Cost file

`cloudgear.cost.prototxt` sits beside the config:

```
budget { env: "prod" warn_usd: 400 limit_usd: 500 }
usage { function: "foo" requests_per_month: 2000000 duration_ms: 120 }
```

- `env` matches `--env`. A budget without `env` applies when no other one matches.
- `generate` MUST NOT read the file. Without it, `plan` and `apply` MUST behave as they do now.
- A file that does not parse, or names an unknown function, MUST fail `plan` and `apply`.
- Usage is per function, the unit `cloudgear cost` prices. A scheduled function SHOULD take its count
  from the schedule. A function with no number counts as zero and MUST be named in the output.

## Estimate

Fixed monthly total, plus each function's requests times its price per million invocations.

```
monthly estimate  $412 -> $438 (+6%)  limit $500  ok  (3 items not priced)
```

A completed `apply` MUST save the fixed and per-function prices in state, because state holds no earlier
call counts. `plan` applies the current usage numbers to both sides, so editing usage alone is not a change.
With no saved prices, the whole estimate counts as added.

## Over the limit

- Past `warn_usd`, the summary line MUST say so.
- `apply` MUST refuse when the change raises the estimate and the result is over `limit_usd`.
  `--auto-approve` MUST NOT skip this. `destroy` is never checked.
- Approving means raising `limit_usd` in the cost file. There is no second identity and no override flag.
  A team SHOULD give the file its own CODEOWNERS entry.

## Limits of the check

Storage, data transfer, CDN traffic, resources outside AWS and uncounted accesses are not priced, and a
call in a loop counts once. The limit is not a spending cap.

## Questions from the design

| Question | Decision |
| --- | --- |
| Who approves a budget change when one person does everything? | Raising the limit in the cost file |
| Usage per route or per resource? | Per function |
| Infracost's terms of service | Not read; budgets use the built-in price book |

## Build order

1. Read the cost file and add the monthly total to `cloudgear cost`.
2. Show the summary line in `plan` and save prices in state on `apply`.
3. Refuse over-limit changes in `apply`.
