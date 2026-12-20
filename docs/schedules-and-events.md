# Scheduled functions and events

## Scheduled functions

A function can also run on a schedule, with a `cron` template string (standard
five fields, minute hour day-of-month month day-of-week, always UTC), either as
a route option or with the `@schedule` decorator:

```ts
import { FunctionRouter, cron, schedule } from "@cloudgear/functions";

export class Jobs {
  @schedule(cron`0 3 * * *`)
  static async nightly() { /* no route, no URL */ }
}
new FunctionRouter("aws").url("GET", "/report", report, { schedule: cron`*/15 * * * *` });
```

- `@schedule` goes on a method of a class and makes it a function of its own,
  with no route and no function URL. A `static` method needs an exported class;
  an instance method needs exactly one exported instance of its class
  (`export const jobs = new Jobs()`). `@schedule` and the `schedule` option MAY
  be combined and repeated, and an app MAY have no
  routes at all. Both are read by `generate`, so the value MUST be a literal
  `cron` template without `${}`; they do nothing at runtime.
- On AWS each expression becomes an EventBridge rule (`@aws.Schedule`) that
  targets the function, plus a Lambda permission for `events.amazonaws.com`.
  `cron` is converted to EventBridge's six-field form (`*/15 * * * *` becomes
  `cron(0/15 * * * ? *)`). Seconds are not supported, and day-of-month and
  day-of-week MUST NOT both be restricted.
- A schedule MAY carry a query string, for one function that does several jobs
  (as a Vercel cron path like `/api/cron?job=db-backup` does):
  `schedule: [{ cron: cron`27 7 1 * *`, query: { job: "db-backup" } }, ...]`, or the
  same object inside `@schedule(...)`. Names and values MUST be literals using only
  letters, digits and `_ . : / -`. Each one is its own EventBridge rule, so
  changing a query replaces the rule. The run gets the query in its input
  (`{ scheduledTime, rule, query }`), and with `request: true` in `request.query`.
  A scheduled run with a query and `request: true` also looks like a Vercel cron call: its
  `User-Agent` is `vercel-cron/1.0` and, when the function has a `CRON_SECRET`
  environment variable (declare it with `env`, see [Secrets](secrets.md)), it sends
  `Authorization: Bearer <CRON_SECRET>`, which is what such handlers check.
- The function is called with `{ scheduledTime, rule }` and no `context.auth`;
  token verification on the API domain does not apply to it. A run that ends
  in a 5xx is thrown, so Lambda records it and, as for any asynchronous
  invocation, retries it up to twice (set the function's maximum retry
  attempts to 0 for at most one run); so is a 4xx result, which means a guard that refuses the run. Scheduled runs do not happen under `listen()`.
- Changing an expression or the function's name replaces the rule. The
  provider profile names the deployer type (`schedule.type` in
  `cli/internal/providers`), so another provider's scheduler (Cloud Scheduler on GCP)
  is a new deployer, not yet implemented.

## Events: `@cloudgear/events`

A function can also run when an event is published on a bus, as an alternative
to a schedule (the two MAY be combined):

```ts
import { FunctionRouter } from "@cloudgear/functions";
import { EventBus, on } from "@cloudgear/events";

const orders = new EventBus("aws", { name: "orders" }); // omit the name for the account's default bus

export async function charge({ id }: { id: string }) {
  await orders.publish("order.created", { id });       // source defaults to "cloudgear"
  return { id };
}

export class Mail {
  @on(orders.event({ type: "order.created", source: "cloudgear" }))
  static async receipt(order: { id: string }, context: { event?: { id: string; type: string; source: string } }) { /* ... */ }
}

new FunctionRouter("aws")
  .url("POST", "/charge", charge)
  .url("POST", "/refund", refund, { on: orders.event("order.refunded") });
```

- `bus.event("type")` or `bus.event({ type, source })` is the trigger. It goes in
  a route's `on` option (one, or an array) or in `@on(...)` on a class method,
  like `schedule` and `@schedule`. `@on` makes a function with no route and no
  function URL. Everything MUST be a literal, and the bus MUST be assigned to a
  variable, since `generate` reads it without running your code.
- On AWS a named bus is created as `<project>-<name>` and removed again by
  `destroy`; the default bus is never created or deleted. Each trigger becomes
  an EventBridge rule (`@aws.EventRule`) matching `detail-type` (and `source`,
  when given) that targets the function, plus a Lambda permission for
  `events.amazonaws.com`.
- The function receives the event's `detail` as its input (an object; any other
  JSON value arrives as `{ detail }`) and the event's `id`, `type`, `source` and
  `time` as `context.event`. A run that ends in a 5xx is thrown, so Lambda
  retries it as for any asynchronous invocation; a 4xx answer is logged and not
  retried, since the same event would fail again.
- `bus.publish(type, detail, { source })` returns the event id. A function that
  calls it is granted `events:PutEvents` on exactly that bus and finds the bus
  name in `CLOUDGEAR_EVENTBUS_<NAME>`. `publish` is traced through aliases of the
  bus variable; a bus passed to another function as a value is not, and
  `generate` warns. Declare each bus once and import it, and use bus names
  that stay different after `-`, `.` and `_` are treated alike. A function that
  handles a bus's events and publishes to it gets a warning, since publishing
  the type it handles loops. A detail is limited to about 250 KB.
- Publishers MUST NOT use a `source` starting with `aws.`. Matching is on type
  and source only for now; a `detail` pattern is not supported. Events are
  delivered at least once, so handlers SHOULD be idempotent. Only `aws` is
  supported; set `CLOUDGEAR_EVENTS_DRIVER=memory` to record published events
  in tests (`memoryEvents()` from `@cloudgear/events/drivers/memory`).
