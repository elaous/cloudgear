# Developing cloudgear

For contributors: where each part of the code lives, and how to test and lint it. See also [CONTRIBUTING.md](../CONTRIBUTING.md).

## Code map

Where each moving part lives, since several are called across packages. The CLI is the Go module under `cli/`
(`cli/cmd/cloudgear` is the command, `cli/internal/` holds the rest); the TypeScript packages hold the declarations
and the runtime that apps import.

| Name | Defined in | Used by |
| --- | --- | --- |
| `BlobStore`, `BLOB_OPERATIONS`, `BlobStore.envVarFor` | `ts/packages/blob/index.ts` | apps; `cli/internal/analyze` (method to access); `cli/internal/generate` (env var) |
| `createHandler` | `ts/packages/functions/drivers/aws.ts` | bundle entry generated in `cli/internal/bundle` |
| `grant`, `normalizeBlobPath` | `ts/packages/blob/index.ts` | apps; `cli/internal/analyze` |
| the analyzer | `cli/internal/analyze`, `cli/internal/analyze/tsfront` | `cli/internal/generate` |
| provider profiles (service types, permissions, option schemas) | `cli/internal/providers` | `cli/internal/generate`, `cli/internal/plan` |
| GCP function adapter | `ts/packages/functions/drivers/gcp.ts` | bundles (`cli/internal/bundle`) |
| `DNS` | `ts/packages/dns/index.ts` | apps; `cli/internal/analyze` |
| `registerDnsDriver`, `createDnsDriver` | `ts/packages/dns/driver.ts` | `DNS`; custom drivers |
| DNS drivers (Route 53, Gandi, Vercel) | `cli/internal/drivers/dns` | `cli/internal/drivers/aws` |
| `Cert`, `CDN` | `ts/packages/cdn/index.ts` | apps; `cli/internal/analyze` |
| `policy`, `permissions` | `ts/packages/blob/index.ts` | apps; `cli/internal/analyze` |
| `cron`, `schedule` | `ts/packages/functions/cron.ts` | apps; `cli/internal/analyze`, `cli/internal/cron` |
| `groupRoutes`, `conflictingGroups` (CloudFront paths) | `cli/internal/routes` | `cli/internal/analyze`, `cli/internal/plan` |
| `debug`, `timed`, `redact` | `ts/packages/debug/index.ts` | every package |
| `encodeConfig` / `decodeConfig`, prototxt codec | `cli/internal/config`, `cli/internal/prototxt` | `generate`, `plan`, `apply` |
| `plan`, `DesiredEntries`, site changes | `cli/internal/plan` | `cli/cmd/cloudgear` |
| the apply loop, `apply.Register`, `endpoints.json` | `cli/internal/apply` | `cli/cmd/cloudgear` |
| state file | `cli/internal/state` | `cli/cmd/cloudgear` |
| `StateStore`, local and S3 stores, the lock (`Hold`) | `cli/internal/statestore` | `cli/cmd/cloudgear` |
| `cloudgear state` | `cli/internal/statecmd` | `cli/cmd/cloudgear` |
| AWS drivers (S3 and sites, Lambda, API Gateway, schedule, event bus and rules) | `cli/internal/drivers/aws` | `apply.Register("aws", ...)` |
| GCP drivers (GCS, Cloud Functions, Certificate Manager, Cloud CDN, API Gateway) and bucket grants | `cli/internal/drivers/gcp` | `apply.Register("gcp", ...)` |
| `neonApiKey`, Neon projects | `cli/internal/drivers/neon` | `apply.Register("neon", ...)` |
| `Database` | `ts/packages/database/index.ts` | apps; `cli/internal/analyze` |
| `Registry` | `ts/packages/registry/index.ts` | apps; `cli/internal/analyze` |
| `Stream` | `ts/packages/stream/index.ts` | apps; `cli/internal/analyze` |
| `Network` | `ts/packages/network/index.ts` | apps; `cli/internal/analyze` |
| `Cache` | `ts/packages/cache/index.ts` | apps; `cli/internal/analyze` |
| `Instance` | `ts/packages/instance/index.ts` | apps; `cli/internal/analyze` |
| `EventBus`, `on` | `ts/packages/events/index.ts` | apps; `cli/internal/analyze` |
| `SecretStore` | `ts/packages/secrets/index.ts` | apps; `cli/internal/analyze` |
| environment scan, `local.env` | `cli/internal/analyze`, `cli/internal/generate`, `cli/internal/localenv`, `cli/internal/envfile` | `generate` |
| resource tags | `cli/internal/drivers/aws/tags.go` | the AWS drivers |

## Testing

```sh
bun test                       # the TypeScript libraries and the conformance tests
bun test ts/tests/table.test.ts   # one file
bun run typecheck              # tsc --noEmit
cd cli && go test ./...        # the CLI; needs Bun for the handler-bundling tests
```

Tests run against fakes and in-memory drivers; they need no AWS credentials.
The Go tests compare the CLI with recorded outputs under `tests/oracle*/` and
`cli/**/testdata/`. On a pull request, CI runs only the TypeScript tests
affected by the changed files (see `ts/scripts/changed-tests.ts`), and a nightly
run covers the full suite.

## Linting

```sh
bun run lint               # biome lint .
```

[Biome](https://biomejs.dev) runs its recommended rules, configured in
`biome.json`; formatting is not checked.
