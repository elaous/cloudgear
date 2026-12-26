# Packages

## Workspace packages

The workspace packages under `ts/packages/` are imported by apps and bundled into
deployed functions. They are not on npm; install from GitHub Releases.

| Package | Purpose |
| --- | --- |
| `@cloudgear/functions` | `FunctionRouter`, `jwtAuth`, `cron`, `schedule`, `response`, the Lambda and Cloud Functions adapters |
| `@cloudgear/blob` | `BlobStore`, `policy`, `permissions`, `grant` |
| `@cloudgear/cdn` | `Cert` and `CDN`; `@cloudgear/cdn/client` is the browser-safe `fetch` client |
| `@cloudgear/dns` | `DNS` and its Gandi, Route 53 and Vercel drivers |
| `@cloudgear/events` | `EventBus` and `on` |
| `@cloudgear/mail` | `Mailer` (SES) |
| `@cloudgear/database` | `Database` (Neon) |
| `@cloudgear/registry` | `Registry` (ECR) |
| `@cloudgear/stream` | `Stream` (Kinesis) |
| `@cloudgear/network` | `Network` (existing VPC) |
| `@cloudgear/cache` | `Cache` (ElastiCache) |
| `@cloudgear/instance` | `Instance` (EC2) |
| `@cloudgear/secrets` | `SecretStore` |
| `@cloudgear/driver-suite` | The scenarios a blob, secrets, table or DNS driver passes; see [Drivers](drivers.md) |
| `@cloudgear/core` | One import for the decorators and helpers, plus `guard` |
| `@cloudgear/debug` | `CG_DEBUG` logging |

## `@cloudgear/core`

One import for the decorators and helpers an app uses: `policy`, `permissions`,
`grant`, `schedule`, `cron`, `jwtAuth` and `response` (re-exported unchanged
from `@cloudgear/blob` and `@cloudgear/functions`, which the analyzer follows
through the re-export), plus `guard`:

```ts
import { claim, guard, permissions, policy } from "@cloudgear/core";

export class Reports {
  @guard(claim("role", "admin"))
  @policy(reports, { permissions: [permissions.Get] })
  static async read({ id }: { id: string }) { /* ... */ }
}
```

`@guard(...checks)` runs the method only when every check passes, otherwise it
answers `401` (no caller) or `403` (a caller the checks refuse) without calling
it. A check is `(input, context) => boolean | Promise<boolean>` and sees
`context.auth`, which comes from the router's `authenticate`, `jwtAuth` or a
trusted router call, so a guard is only as good as the authentication behind
it. Built in: `authenticated()`, `claim(name, value | predicate?)`, `allOf`,
`anyOf` and `not`. Checks are evaluated in order and stop at the first refusal;
a check that throws is a 500, never a refusal. Stores a check uses count as the
function's own uses, like any other code in it. A guard works on methods like
`@policy` and `@schedule` do (static, or instance through an exported
instance), and wraps the method, so the order of decorators does not matter.
The wrapper is async (a sync method then returns a promise, which the router
awaits) and keeps the method's name. The input is the first argument and the
context the last, so it also works with the `response` option; with `request`
the first argument, and so the checks' input, is the request. Several contexts
carry no caller, so a guarded route there always answers 401: `public: true`
routes, `authenticated: "none"`, a router served through a CDN or API domain
without `jwtAuth`, GCP, and scheduled runs (a scheduled run that a guard
refuses fails, so do not guard a scheduled method).
