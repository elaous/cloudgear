# cloudgear

Write an HTTP API as plain TypeScript functions, and cloudgear infers the
cloud infrastructure for it: one serverless function per routed function,
the storage those functions use, and the least-privilege permissions
between them, in a plan you review before you apply. Think Terraform, but the config is derived from your code.

## Requirements

- [Go](https://go.dev) 1.26.12 or later builds the CLI, which is a Go program (`cli/`).
- [Bun](https://bun.sh) 1.x bundles TypeScript handlers and runs the router and
  the tests (the repository is developed against Bun 1.4).
- An AWS account and credentials from the standard AWS provider chain, only for
  `apply`, `import`, `destroy`, `invalidate` and `secrets`; `generate`, `plan`
  (which compares the config with the state file and calls no cloud API) and
  local runs need none.
- Deployed functions run on Node.js 22 (`nodejs22.x` on Lambda).

## Install

cloudgear is installed from GitHub only; it is not published to npm, PyPI or the Go module proxy.

```sh
go install github.com/elaous/cloudgear/cli/cmd/cloudgear@vX.Y.Z
cloudgear --version
```

Replace `X.Y.Z` with a version from the [Releases page](https://github.com/elaous/cloudgear/releases).
Prebuilt CLI binaries, the TypeScript packages, the Python package and the Go runtime are covered in
[docs/install.md](docs/install.md). To work on cloudgear itself, clone the repository, run `bun install`, and build
the CLI with `cd cli && go install ./cmd/cloudgear`.

## Quick start

`cloudgear init` writes a starter `setup.ts` (or `setup.go`, `setup.py`) to begin from; it never overwrites a file.

Write the API as plain functions and register them on a `FunctionRouter`:

```ts
// main.ts
import { FunctionRouter } from "@cloudgear/functions";
import * as functions from "server/api";

const router = new FunctionRouter("aws", { authenticated: "iam" })
  .url("POST", "/foo/{param}", functions.foo, { name: "createFoo" })
  .url("GET", "/foo/{param}", functions.getFoo);
const urls = router.listen(); // { createFoo: "...", getFoo: "..." }
```

```ts
// server/api.ts
import * as types from "server/types";
import { BlobStore } from "@cloudgear/blob";
import { response } from "@cloudgear/functions";

const store = new BlobStore("aws", "://myblob"); // cloudgear: dry

export async function foo(input: types.FooInput): Promise<types.FooOutput> {
  await store.put(`foo/${input.param}.json`, { name: input.name });
  return { timestamp: new Date() };
}

export async function getFoo(input: types.GetFooInput) {
  return (await store.getJson(`foo/${input.param}.json`)) ?? response({ error: "not found" }, { status: 404 });
}
```

Then let cloudgear derive and deploy the infrastructure:

```sh
cloudgear generate main.ts   # analyze the app -> cloudgear.prototxt, cloudgear.graph.svg + function bundles
cloudgear plan               # diff the config against .cloudgear/state.json; needs no AWS credentials
cloudgear cost               # estimate monthly and per-request cost, see docs/cost.md
cloudgear apply              # create/update/delete cloud resources
cloudgear destroy            # tear down everything cloudgear created
```

`generate` turns each routed function into a serverless function, each `BlobStore` into a bucket, and each store
call into the permission it needs; `// cloudgear: dry` marks a bucket that already exists, so it is used but not
created. `plan` shows the result before anything is created. To try it without writing an
app, run `generate` and `plan` in [`examples/router-app`](examples/router-app) (3 functions, 2 resources), or in
[`examples/cdn-app`](examples/cdn-app) for an app with domains and a CDN.

`cloudgear --help` lists the commands and their options; [docs/cli.md](docs/cli.md) covers every command and option.

## Documentation

| Page | What it covers |
| --- | --- |
| [Install](docs/install.md) | Prebuilt binaries, the TypeScript, Python and Go packages, versions and tags |
| [The setup file](docs/setup-file.md) | How `setup.ts` is both read by the CLI and run as clients, `env` and `process`, and the browser entries |
| [Functions and the router](docs/app.md) | Routes, request and response, files, the router at run time, IAM and end-user authentication |
| [Domains, certificates and CDNs](docs/domains-and-cdn.md) | `DNS`, `Cert` and `CDN`, serving the router through a CDN, identity on the API domain |
| [Blob storage and static websites](docs/storage.md) | `BlobStore` and `BlobStoreWebSite` |
| [Scheduled functions and events](docs/schedules-and-events.md) | Scheduled functions and `@cloudgear/events` |
| [Resource graph across apps](docs/graph.md) | `cloudgear graph`: join several apps, and how each link is known |
| [Cost estimates](docs/cost.md) | `cloudgear cost`: monthly and per-invocation prices from the config and store calls |
| [Budget plan](docs/budget-plan.md) | Planned budgets in `plan` and `apply`; not built |
| [Status page plan](docs/status-page-plan.md) | Planned generator for product and internal status pages; not built |
| [Secrets](docs/secrets.md) | `@cloudgear/secrets` and `cloudgear secrets` |
| [Databases, caches, networks and other resources](docs/resources.md) | Databases, registries, streams, networks, caches, instances, mail, tables and IAM policies |
| [Providers, hybrid clouds and Google Cloud](docs/clouds.md) | Provider options, mixing providers, and what deploys on GCP |
| [Command-line reference](docs/cli.md) | Every command and option, plan/apply/destroy, permissions, tags, regions, debugging |
| [What `cloudgear generate` infers](docs/generate.md) | The analysis, environment variables, the config format and deploy-time references |
| [Remote state](docs/state.md) | Keeping state in S3, locking and `cloudgear state` |
| [Importing existing resources](docs/import.md) | `cloudgear import` |
| [Drivers](docs/drivers.md) | Registering a runtime driver, and testing one with the driver suite |
| [Packages](docs/packages.md) | The workspace packages and `@cloudgear/core` |
| [Developing cloudgear](docs/development.md) | Code map, tests and linting |

Design records: [the Go CLI](docs/go-cli.md), [a CDN for GCS website buckets](docs/gcp-cdn.md) and
[AWS drivers for DynamoDB, SES, RDS and Route 53 zones](docs/aws-extra-drivers.md).

## Status

Early draft. `aws` has the deploy drivers; `gcp` deploys buckets, functions, Cloud CDN and API Gateway so far (see [docs/clouds.md](docs/clouds.md));
`BlobStore` is the only storage client. Function URLs are IAM-protected, so
the router needs AWS credentials (see [Authentication](docs/app.md#authentication)). Input objects are not
validated against their TypeScript types at runtime. An app has any number of
CDNs for static sites but at most one that serves the router. Static sites upload to
AWS and GCS buckets; a `CDN` serves an AWS bucket through CloudFront or a public GCS bucket through Cloud CDN.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) and [docs/development.md](docs/development.md). Participation is covered by the
[Code of Conduct](CODE_OF_CONDUCT.md). Report vulnerabilities as described in
[SECURITY.md](SECURITY.md).

## Licence

[MIT](LICENSE).
