# Providers, hybrid clouds and Google Cloud

## Provider options

Settings that have no dedicated option go in `options`, a map of string,
number or boolean literals (written as strings) that `generate` reads and stores
in the config as a proto `map<string, string>` on `Resource`, `Function`,
`Certificate`, `Cdn` and `Api`. They are part of each entry's compared `spec`, so
changing one updates the entry. Unknown keys and invalid values fail
`generate` and `plan`, listing the supported keys.

```ts
new BlobStore("aws", "://data", { options: { versioning: true } });
new FunctionRouter("aws", { functionOptions: { tracing: "Active", "env.STAGE": "prod" } })
  .url("GET", "/report", report, { options: { ephemeral_storage_mb: 2048 } });
new Cert("aws", dns, { options: { key_algorithm: "EC_prime256v1" } });
new CDN("aws", cert, { bucket, options: { price_class: "PriceClass_100" } });
```

| Type | Keys |
| --- | --- |
| `@aws.S3` | `versioning` (`true`, `false`), `object_lock` (`true`: enables S3 Object Lock and turns versioning on; MUST NOT be turned off once set; conflicts with `versioning: "false"`) |
| `@aws.Lambda` | `tracing` (`Active`, `PassThrough`), `ephemeral_storage_mb` (512 to 10240), `env.<NAME>` |
| `@aws.CloudFront` | `price_class` (`PriceClass_100`, `PriceClass_200`, `PriceClass_All`; also the typed `priceClass: "PriceClass_100"` on the `CDN`), `default_root_object`, `web_acl` (`true` to keep the distribution's own, or a WAFv2 web ACL ARN in `us-east-1`), `response_headers_policy` (the id of a CloudFront response headers policy, see [Response headers](domains-and-cdn.md#response-headers)) |
| `@aws.Certificate` | `key_algorithm` (`RSA_2048`, `EC_prime256v1`, `EC_secp384r1`) |

A function's options are the router's `functionOptions` overridden by its
routes' `options`; the routes of one function MUST give it identical options (or none). `tracing: "Active"` also lets the role write X-Ray segments. `env.<NAME>`
MUST be a plain identifier (letters, digits and `_`, starting with a letter), MUST NOT start with `AWS_`,
`CLOUDGEAR_` or `LAMBDA_`, and cannot be `NODE_OPTIONS`.
Declaring a store twice with different options fails. An existing certificate
cannot change `key_algorithm`. Add a key by extending `options` in
`cli/internal/providers` and handling it in the driver.

## Hybrid clouds

Each entry in the config names its own provider through its `type`
(`@aws.S3`, `@gcp.GCS`, `@gcp.CloudFunction`). The top-level `provider` is the
router's provider, and every function runs there. A `BlobStore` MAY use any
provider, so an app can have functions on GCP, a bucket on AWS and another on
GCS:

```ts
const archive = new BlobStore("aws", "://archive");
const cache = new BlobStore("gcp", "gs://cache");
new FunctionRouter("gcp").url("GET", "/report/{id}", getReport);
```

```
provider: "gcp"
resource { name: "archive"  type: "@aws.S3"  physical_name: "archive" ... }
resource { name: "cache"    type: "@gcp.GCS" physical_name: "cache" ... }
function {
  name: "getReport"
  type: "@gcp.CloudFunction"   runtime: "nodejs22"  timeout_s: 60
  permission { resource: "archive"  action: "s3:GetObject"  action: "s3:ListBucket" }
  permission { resource: "cache"    action: "storage.objects.get" }
  env { key: "CLOUDGEAR_BLOB_ARCHIVE"  value_from: "archive" }
  env { key: "CLOUDGEAR_BLOB_CACHE"    value_from: "cache" }
  ...
}
```

A function's permissions are written in the vocabulary of the store's provider
(IAM actions for S3, `storage.objects.*` permissions for GCS). On GCP a function
runs as a service account, which its deployer creates and grants on the
function's own buckets, as AWS creates a role for a Lambda. `provider` profiles
in `cli/internal/providers` hold each provider's types, defaults, permission
mapping, option keys and reserved environment names.

What exists today: the config, `generate` (a Cloud Functions HTTP adapter
bundles the functions) and `plan` handle several providers, and GCP has
deployers for buckets and functions (see [Google Cloud](#google-cloud) below). Nothing else on
GCP deploys yet, so `apply` stops before changing anything when the plan holds a
type no driver handles, and a CDN, an API domain or a schedule needs a provider
that supports it (AWS). Access from a function to a
store of another provider is not provisioned yet: `generate` warns, and the
function gets no credentials for the store. A mechanism (a stored key, workload
identity federation, a signed URL) registers under
`"<function provider>-><store provider>"` in `CROSS_PROVIDER_ACCESS`, and a
driver set per provider is registered with `apply.Register` in `cli/internal/apply`. `apply` and
`destroy` use the deployers of the providers in the planned actions, so removing
the last GCP entry lets `destroy` run with AWS alone. The GCP adapter never
trusts a caller identity sent in the request, because nothing authenticates
callers before it runs; the router's API domain needs provider `aws`.

## Google Cloud

GCP support is partial. Buckets and functions deploy so far; the rest is
planned, one resource at a time.

- **Credentials.** cloudgear uses your Application Default Credentials and never
  stores or prints a key. Run `gcloud auth application-default login` (or point
  `GOOGLE_APPLICATION_CREDENTIALS` at a service account file) before `apply`.
- **Project.** A resource lives in the project named by its `project` option,
  else `GOOGLE_CLOUD_PROJECT`, else the project of your credentials. With none
  of them `apply` stops before creating anything, and shows why the lookup
  failed when your credentials could not be loaded.
- **Buckets.** `new BlobStore("gcp", "gs://assets", { options: { ... } })`:

| Option | Default | Meaning |
| --- | --- | --- |
| `project` | see above | The GCP project id |
| `location` | `US` | A multi-region such as `US` or `EU`, or a region such as `us-central1`; cannot change later |
| `storage_class` | `STANDARD` | `STANDARD`, `NEARLINE`, `COLDLINE` or `ARCHIVE` |
| `versioning` | `false` | Keep old object versions |
| `public_read` | off | `"true"` lets everyone read every object; required by a `CDN` (see Serving a GCS bucket through Cloud CDN) |

  A new bucket is private: uniform bucket-level access is on and public access is
  prevented. cloudgear labels it with its tags, converted to GCP's label rules
  (lowercase letters, digits, `_` and `-`); two tags that become the same label,
  or a tag starting with `goog`, stop `apply` with an error. Bucket names are
  global, so creating one that exists fails and points at `cloudgear import`.
  Changing `versioning` or `storage_class` updates the bucket; changing
  `location` or `project` is an error.
- **Serving a GCS bucket through Cloud CDN.** `new CDN("gcp", cert, { bucket })` with a `Cert("gcp", dns)`
  serves a bucket from Cloud CDN behind a global external HTTP(S) load balancer. The bucket MUST say
  `options: { public_read: "true" }`: the CDN reads it as an anonymous viewer, so `apply` sets
  `publicAccessPrevention` to `inherited` and grants `roles/storage.legacyObjectReader` to `allUsers`,
  which makes every object in the bucket public, and the role also lets anyone list the bucket through
  the Storage API and read objects directly, around the CDN. `plan` shows the option
  as a bucket change. An organization policy (`constraints/storage.publicAccessPrevention` or
  domain-restricted sharing) can forbid this; `apply` names both when GCS refuses. A bucket that stays
  private needs a different design (see [gcp-cdn.md](gcp-cdn.md)).
  `apply` creates a Certificate Manager certificate validated through a `_acme-challenge` `CNAME`
  written with the `DNS` driver (wildcards work), then a global address, a backend bucket with Cloud
  CDN enabled, a certificate map, a URL map, an HTTPS proxy and forwarding rule on port 443, an
  HTTP to HTTPS redirect on port 80, and an `A` record to the address. A record that already exists
  on the name stops `apply`. `destroy` removes what `apply` created, the `A` record only if it still
  points at the address, and the public binding only if `apply` added it. `invalidate` clears the
  cache through the URL map; `status`, `url()` and `check-dns` work for it.
  The CDN serves the bucket root only (no `path`), has no router origin, attached origins,
  `priceClass` or `webAcl`, and `DNS` can be `gandi`, `aws` or `vercel` (no Cloud DNS driver).
  The identity needs, in the bucket's project, `compute.addresses.*`, `compute.backendBuckets.*`,
  `compute.urlMaps.*`, `compute.targetHttpsProxies.*`, `compute.targetHttpProxies.*`,
  `compute.globalForwardingRules.*`, `compute.globalOperations.get`, `certificatemanager.*` and
  `storage.buckets.getIamPolicy` and `setIamPolicy` (for example `roles/compute.loadBalancerAdmin`,
  `roles/certificatemanager.editor` and `roles/storage.admin`). It costs a forwarding rule per port
  plus a reserved address, Cloud CDN cache fill and egress, and a per-request fee; check current pricing.
  `status` looks in `GOOGLE_CLOUD_PROJECT` or the credentials' project, not the bucket's `project` option.
  Two gcp CDNs cannot serve one bucket, and CDNs that share a wildcard certificate need buckets in one project.
  A failed certificate is deleted and the next `apply` requests a new one.
  The Compute and Certificate Manager calls are tested against fakes only; the first run against a
  real project is not yet documented.
- **Import and delete.** As with S3, `cloudgear import` only records a bucket;
  `apply` and `destroy` never change or delete an imported one. A bucket cloudgear
  created is deleted only if it is empty, and never has its objects removed.
- **Permissions.** The identity needs `storage.buckets.create`, `get`, `update`
  and `delete` (for example `roles/storage.admin` on the project).
- **Functions.** `new FunctionRouter("gcp", { region: "us-central1", project: "my-project-123" })`
  deploys each function as a 2nd-generation Cloud Function (Node.js 22). `region`
  is a GCP region; `project` is optional and resolves as above.
  - Each function runs as its own service account, `cg-<function id>`, which
    cloudgear creates. A service account that already exists is used and is not
    deleted with the function.
  - The code is uploaded through Cloud Functions' own upload URL, so no bucket
    is needed. Google builds it, which takes minutes; `apply` waits up to 10
    minutes. If it gives up, the deploy is left running: run `apply` again and it
    picks that function up (cloudgear recognizes its own functions by their
    labels) instead of starting another. A function named like yours that
    cloudgear did not deploy is never touched; adopt it with `cloudgear import`.
  - `authenticated: "none"` lets anyone with the URL call it. 2nd-generation
    functions run on Cloud Run, so cloudgear grants `allUsers` the invoker role
    on both the function and its Cloud Run service (an organization policy can
    forbid that). `authenticated: "iam"` leaves it private; cloudgear grants no
    caller, and the router's `invoker` list, which holds AWS principals, is not
    used on GCP.
  - Function options: `project`, `max_instances` (once set it cannot be removed,
    only changed), and `env.<NAME>` variables. A route's own `options` MUST NOT set
    `project` when the router does. Memory and timeout follow the provider
    defaults (256 MiB, 60 s).
  - **Bucket access.** A function can use the GCS buckets in the same config
    (`new BlobStore("gcp", "gs://assets")`; `@cloudgear/blob` has a built-in GCS
    driver that uses the function's own credentials). `apply` gives the
    function's service account the roles its calls need on those buckets:
    reading or listing gets `roles/storage.objectViewer`, writing
    `roles/storage.objectCreator`, and deleting `roles/storage.objectUser`
    (which also allows overwriting). A store with a path (`path: "reports/"`)
    gets an IAM condition limiting the grant to object names under it, which
    needs uniform bucket-level access (buckets cloudgear creates have it). Only
    bindings cloudgear recorded are ever removed, so other people's access on the
    same roles is left alone, and the grants are taken back before the service
    account is deleted. A store on another provider is not granted anything.
    If a grant fails part way, the ones already made stay recorded and the next
    `apply` finishes the rest. A binding that was already there is not recorded
    and so is never taken away. If a bucket's policy cannot be edited while the
    function is being deleted, cloudgear says so and carries on, so the account
    is not left behind; remove that binding by hand.
  - **Limits of the grants.** Overwriting an object needs the delete permission
    in GCS, so a function that only writes can create objects but not replace
    them; declare delete too if it needs to overwrite. Reading alone also lets
    it list, and deleting also lets it read and overwrite, because the
    predefined roles are broader than the permission asked for. A function that
    runs on the project's default service account (one imported that way) is
    refused, because cloudgear will not give a shared account bucket access.
  - Schedules and a router CDN are not available on GCP. A router MAY be served by
    Google Cloud API Gateway instead; see "Serving a router through API Gateway" below.
  - Before the first `apply`, enable the Cloud Functions, Cloud Build, Artifact
    Registry and Cloud Run APIs in the project. cloudgear does not enable APIs.
  - The identity needs to create and delete functions and service accounts and
    to act as the new service account (for example `roles/cloudfunctions.admin`,
    `roles/iam.serviceAccountAdmin` and `roles/iam.serviceAccountUser`), and to
    change the IAM policy of the buckets the functions use (for example
    `roles/storage.admin`).
  - Removing a function deletes it and the service account cloudgear made. When a
    build fails outright, the function and the service account made for it are
    removed again, unless the function could not be removed, in which case the
    account stays because the function still uses it. A timeout or a passing error
    cleans up nothing, so the next `apply` can resume.
- **Serving a router through API Gateway.** A config with an `api` block whose
  `provider` is `gcp` serves the router's routed Cloud Functions from a Google Cloud
  API Gateway. The block is the opt-in: a gcp config without it deploys exactly as
  before. The analyzer (TypeScript, Go and Python setups) does not produce the block, so
  it is written in the config by hand and `generate` keeps it.
  ```
  api { provider: "gcp"  domain: "api.example.com"  options { key: "project" value: "my-project-123" } }
  ```
  - `domain` names the API and the gateway; it is not served. API Gateway has no
    custom domains, so the router's URL is the gateway's default hostname,
    `https://<gateway id>-<hash>.<region code>.gateway.dev`, which `apply` prints and
    writes to `endpoints.json` under `api`. A custom domain needs an external HTTPS
    load balancer with an API Gateway serverless network endpoint group, which
    cloudgear does not create. No `cert` is used.
  - Options: `project` (resolves as for functions) and `region` (default: the router's
    region). The region MUST be one API Gateway supports: `asia-northeast1`,
    `australia-southeast1`, `europe-west1`, `europe-west2`, `us-central1`, `us-east1`,
    `us-east4`, `us-west2`, `us-west3`, `us-west4`; any other is refused at `plan`.
  - `apply` enables the API Gateway, Service Management and Service Control APIs and
    the API's managed service, creates an API, a service account `cg-gw-<hash>` for the
    gateway, an API config and a gateway. API configs are immutable, so a change to the
    routes creates a config named after the hash of its OpenAPI document, points the
    gateway at it and deletes the older configs cloudgear made. A config that fails to
    build is deleted, so the next `apply` builds it again. State records that the services
    are enabled and the account exists, so applying again with no change makes no write
    call. Changing the `project` or `region` option deletes the old gateway, its configs,
    its API and its account first, then builds the new one. Delete order is gateway,
    configs, API, then the invoker grants and the service account when cloudgear created
    it. The enabled services are left enabled. A gateway or API with the derived name
    that cloudgear did not deploy is refused unless it was adopted with `cloudgear import`.
  - Each route becomes an OpenAPI 2.0 operation with `x-google-backend` set to the
    function's URL and `path_translation: APPEND_PATH_TO_ADDRESS`. `"*"` (`ANY`)
    expands to `get`, `put`, `post`, `delete`, `options`, `head` and `patch` for the
    methods no other route names on that path. `{param}` segments are single-segment
    path parameters. The gateway service account is granted `roles/cloudfunctions.invoker`
    and `roles/run.invoker` on each function it serves and loses them when the function
    leaves the routes or the API is deleted (an imported account keeps them, see below); a grant is recorded as soon as it is made, so
    a failed `apply` leaves nothing it made unrecorded. A new service account takes a
    moment to be known to other services, so `apply` retries the config and the grants
    while it propagates.
  - Limits. API Gateway speaks OpenAPI 2.0 only and has no WebSocket support. It signs
    its call to the function with a Google ID token and moves the caller's own
    `Authorization` header to `X-Forwarded-Authorization`, so a router that verifies
    its own bearer tokens MUST read that header; the function code decides, not cloudgear. With `authenticated: "none"` the
    function stays public at its own URL as well as behind the gateway. Only Cloud
    Functions are served, and a CDN, method routing and attached origins are refused
    with the `api` block on gcp. Adopting through `cloudgear import` finds the gateway
    by the name cloudgear derives from `domain`; it records the gateway's current config,
    which `apply` replaces and deletes, and the service account that config runs as.
  - An imported gateway keeps its service account: `apply` makes no account for it,
    never deletes it, and keeps it across a `region` change. A `project` change moves
    to cloudgear's account.
    - When the account is the one cloudgear makes, `import` records the invoker
      grants it already holds.
    - For any other account, `apply` adds the invoker roles on the routed
      functions and never removes them, because another gateway or workload MAY
      share the account. Remove unused grants by hand.
    - The identity running `apply` MUST be able to act as that account.
    - When the config names no service account, `import` says so and `apply` gives
      the gateway cloudgear's account.
    - When the account cannot be read, `import` fails.
  - The identity running `apply` MUST be able to:
    - enable services (`serviceusage.services.enable`, in
      `roles/serviceusage.serviceUsageAdmin`);
    - manage API Gateway (`roles/apigateway.admin`);
    - create service accounts (`roles/iam.serviceAccountAdmin`);
    - act as the gateway account (`iam.serviceAccounts.actAs`, in
      `roles/iam.serviceAccountUser`), which Google's API Gateway guide requires to
      create a config;
    - change the IAM policy of the served functions (`roles/cloudfunctions.admin`,
      `roles/run.admin`).
  - Google's guides for API Gateway name no `roles/iam.serviceAccountTokenCreator`
    grant for the gateway account. The gateway needs only the invoker roles on each
    backend, which cloudgear grants, so cloudgear grants nothing more.
  - Gateway operations wait up to 20 minutes. After a timeout the next `apply` MAY
    fail until the gateway leaves `UPDATING`; run it again once it has.
  - After a `project` or `region` change, cloudgear builds the new gateway with the
    same API and service account IDs it has just deleted. Whether Google accepts
    re-creating those IDs right away is unverified against live GCP.
  - The API Gateway driver is tested against fakes only; the request shapes follow
    Google's REST reference.
- **Tested against fakes only.** The deployers are tested against stand-ins for
  Google's storage client and for the Cloud Functions and IAM calls, not against
  real GCP. The Cloud Functions field names and routes come from Google's own
  proto definitions. Things I could not verify: the service account
  creation call, the Cloud Run IAM route and the invoker role used for public
  access (`roles/cloudfunctions.invoker` and `roles/run.invoker`), the exact
  text of Google's errors while a new service account propagates, and whether an
  IAM condition on `resource.name` also limits listing. The first real `apply` is
  the real test.
