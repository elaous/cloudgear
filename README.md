# cloudgear

Write your HTTP API in TypeScript and cloudgear plans the cloud infrastructure from it, reviewable before you apply.

Write an HTTP API as plain TypeScript functions, and cloudgear infers the
cloud infrastructure for it: one serverless function per routed function,
the storage those functions use, and the least-privilege permissions
between them. Think Terraform, but the config is derived from your code.

## Requirements

- [Go](https://go.dev) 1.26 or later builds the CLI, which is a Go program (`cli/`).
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

Prebuilt CLI binaries, the TypeScript packages, the Python package and the Go runtime are covered in
[docs/install.md](docs/install.md). To work on cloudgear itself, clone the repository, run `bun install`, and build
the CLI with `cd cli && go install ./cmd/cloudgear`.

## Usage

```sh
cloudgear generate main.ts   # analyze the app -> cloudgear.prototxt, cloudgear.graph.svg + function bundles
cloudgear plan               # diff the config against .cloudgear/state.json
cloudgear apply              # create/update/delete cloud resources
cloudgear import <name> [id] # adopt an existing resource instead of creating it
cloudgear invalidate [path]  # clear the CDN's cache
cloudgear dump-distributions # write each CloudFront distribution's live config as JSON
cloudgear destroy            # tear down everything cloudgear created
cloudgear secrets set|list   # store and check the secrets the app declares
```

`cloudgear --help` prints the commands and options. The Go CLI has every command above, plus `check-dns` and
`state`. `generate` writes the
config (`cloudgear.prototxt`) and the resource graph (`cloudgear.graph.svg`), adds the variables the functions
read to `local.env`, and writes the function bundles under `.cloudgear/build/`; `apply` keeps `.cloudgear/state.json` and
`.cloudgear/endpoints.json` next to the config. Try it on the example app:

```sh
cd examples/router-app
cloudgear generate main.ts   # 3 functions, 2 resources
cloudgear plan               # nothing is created; needs no AWS credentials
```

Options (the command an option applies to is in parentheses):

| Option | Meaning |
| --- | --- |
| `--config <file>` | Config file (default `cloudgear.prototxt`); `.cloudgear/` sits next to it |
| `--project <name>` | Project name that prefixes function names (`generate`; default: the `name` in the entry's `package.json`, else its directory name) |
| `--invoker <arn>` | IAM principal allowed to call the functions (`generate`, repeatable; see Authentication) |
| `--reserved-concurrency <n>` | Cap each function's concurrent executions (`generate`) |
| `--region <region>` | Cloud region (default `$AWS_REGION` or `$AWS_DEFAULT_REGION`) |
| `--env <name>`, `--author <name>`, `--tag <key=value>` | Tags on created resources (`apply`; `import` accepts them but adds no tags; see Tags) |
| `--auto-approve` | Skip the confirmation prompt (`apply`, `destroy`) |
| `--skip-env-check` | Deploy even if a declared secret is not stored (`apply`) |
| `--permissions` | Also list the access each function gets, as a change from the state (`plan`, `apply`, `destroy`) |
| `--local-env <file>`, `--no-local-env` | Dotenv file that gets the variables the functions read (`generate`; default `local.env` beside the config), or leave it alone |
| `--allow-missing-env` | Generate even if the code reads variables nothing provides (`generate`) |
| `--skip-dns-check` | Deploy even if the DNS check finds a conflict or an undelegated zone (`apply`) |
| `--env-file <file>` | Dotenv file whose values `setup.ts` reads through `process.env` (`generate`; variables already in the shell win) |
| `--dns-server <ip>` | Resolver for the DNS check (`check-dns`, `apply`; default: the system's) |
| `--domain <cdn domain>` | Which CDN to invalidate when the app has several (`invalidate`) |
| `--arn <arn>`, `--all` | What `import` adopts (see `cloudgear import`); with `dump-distributions`, `--all` means every distribution that has an alias |
| `--dir <dir>` | Where `dump-distributions` writes, relative to the current directory (default `.cloudgear/distributions`) |
| `--from-envfile <file>`, `--allow-unignored`, `--path <path>`, `--all` | Options of `secrets set` (see Secrets) |

See `examples/router-app` for a complete app and `examples/cdn-app` for one with
domains and a CDN.

## The app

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

Each routed function receives a single input object built from the request:
JSON/form body fields, then query params, then path params (later sources win
on name clashes). A non-object body is passed as `input.body`. The return
value is sent as JSON; return `response(body, { status, headers })` to control
the status or headers. Thrown errors are logged and answered with a generic
`500 {"error": "Internal Server Error"}`.

`.url()` type-checks route path params against the function's input type, so
`.url("GET", "/x/{id}", fn)` fails to compile when `fn`'s input has no `id`.

Instead of a function, the third argument MAY be the path of a script file whose
default export is the handler:

```ts
new FunctionRouter("aws")
  .url("GET", "/hello", "./handlers/hello.ts")
  .url("POST", "/items/{id}", "./handlers/save.ts", { name: "saveItem" });
```

```ts
// handlers/save.ts
export default async function ({ id }: { id: string }) {
  return { id };
}
```

The path MUST be a string literal. `./x` and `../x` are relative to the file
that calls `.url`, like an import; `/x` and `x` start at the project root, the
directory of the nearest `package.json`. `generate` analyzes the script like any
routed function (its `BlobStore` use, `@policy` and input type) and bundles it
on its own. The function is named after the script's path from the project root
(`/api/v/[slug].ts` is `api-v-slug`). Because the router cannot see the
script's types, route params are checked by `generate` and not by the compiler,
and a route without `{ name }` is named `"METHOD /path"`. In local mode the
router imports the script on its first request and answers 500 if it fails to
load or has no default function. A `./x` path is relative to the file that calls
`.url` at run time too, so `.url` MUST be called from the file the path is
written for, and not through a helper in another file.

#### Request, response and files

A function that does not import cloudgear can still get a Vercel-style request
and a response writer, and files, through the route's options:

```ts
import { FunctionRouter, VercelResponse } from "@cloudgear/functions";

new FunctionRouter("aws").url("GET", "/v/{slug}", "/api/v/[slug].ts", {
  include: "dist/index.html",
  request: true,
  response: VercelResponse,
});
```

```ts
// api/v/[slug].ts
import fs from "node:fs";

export default async function (request, response) {
  response.status(200).json({ slug: request.query.slug, html: fs.readFileSync("dist/index.html", "utf8") });
}
```

- `request: true` (default `false`) hands the function a request like
  `IncomingMessage & { query, cookies, body }` instead of its input. `query`
  holds the query string and the path params, `cookies` the parsed cookies and
  `body` the parsed body (JSON and form bodies as objects, anything else as
  text). The request is also a readable stream of the raw body.
- `response` (default none) is given as the import itself, and the function
  receives it after its first argument: `response`, the helper (the function
  returns its output, as usual, built with `response(body, { status, headers })`),
  or `VercelResponse`, a writer like `ServerResponse & { send, json, status,
  redirect }` (the function writes to it and returns nothing; a returned value
  is used only if nothing was written, and the writer MUST be ended, since the
  response waits for it). The writer supports `setHeader`,
  `getHeader`, `removeHeader`, `writeHead`, `write`, `end`, `send`, `json`,
  `status` and `redirect`; text and JSON bodies are sent as text, any other
  content type as base64, and several `Set-Cookie` values stay separate.
- So the arguments are `(request or input, response?, context)`. Without
  `request` the function takes its input, and `generate` checks the route's path
  params against its type; with `request` it does not, since they are in
  `request.query`.
- `include` is a file, a directory (all its files) or an array of them, from the
  project root, that MUST exist when `generate` runs. They are packaged with
  the function at the same relative paths, so the function reads them relative
  to its working directory (`dist/index.html` above); in local mode that is the
  process's working directory, so the app SHOULD start from the project root.
  They are part of the bundle's hash, so a change redeploys the function. An
  `include` MUST NOT leave the project, contain a symbolic link, be the project
  root, `.cloudgear` or `index.mjs`. `generate` refuses more than 250 MB
  (Lambda's unzipped limit) and warns above 40 MB, since Lambda takes a zipped
  package of up to 50 MB directly.
- All routes of one function MUST give the same `include`, `request` and
  `response`. They are not available for providers other than `aws` yet.
- Behind the router in remote mode, the router forwards the original request
  (method, URL, headers and body) to a function that asked for it, including
  its credential headers (`authorization`, `cookie`, the token header). The
  function trusts that request only when it trusts the router, that is with
  `authenticated: "iam"` and no `cert` or CDN; otherwise, and when called
  directly through a cert or a CDN, the request is rebuilt from the Function
  URL event (its cookies joined into `cookie`), so its host is the function
  URL's and not the viewer's. A Lambda payload is limited to 6 MB, and a
  forwarded body travels twice, as input and in the request. A scheduled run
  gets a synthetic `POST https://schedule.invalid/` request whose body is the
  schedule input.

### Runtime: `FunctionRouter`

`new FunctionRouter(provider, options)` takes `authenticated: "iam" | "none"`
(default `"iam"` for `aws`; see Authentication), plus `credentials`, `region`,
`authenticate`, `cert`, `rateLimit`, `mode`, `functionOptions`, `optionalEnv`,
`env`, `endpoints` and `endpointsFile`. `cloudgear generate` reads
`authenticated`, `authenticate`, `region`, `cert`, `functionOptions`,
`optionalEnv` and `env` without running your code, so the options MUST be an
object literal without spread, and `authenticated`, `region`,
`functionOptions` and `optionalEnv` MUST be literals.

`.url(method, path, fn, options?)` takes an optional `{ name }`, the route's
nickname. Without one the name is the function's name (`fn.name`), or
`"METHOD /path"` for anonymous functions. Names MUST be unique per router, so
a function mounted on two routes needs `{ name }` on at least one of them.

The method is `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`, `OPTIONS` or `"*"`: a `"*"` route, such as
`.url("*", "/", "./api/index.ts", { request: true, response: VercelResponse })`, answers every HTTP method on its path,
exactly that path (it does not match sub-paths), and the function reads the real method from its request. When a
specific-method route and a `"*"` route share a path, the specific method MUST win whatever the registration order, so
`"* /x"` and `"GET /x"` coexist, while `"* /x"` twice is a duplicate. On API Gateway a `"*"` route is `ANY /path`. For different overlapping path patterns
(`"* /a/{id}"` and `"GET /a/new"`), local mode follows registration order while CloudFront and API Gateway prefer the
most literal path, so register the more specific routes first. A `HEAD` request goes to a `"*"` route when the path has
no `HEAD` route, and the Lambda handler then answers it with the headers and status but no body.

A handler that returns `null` or `undefined` (or `response(null)`) answers an empty body and adds no `content-type`, as
`None` does in Python and `nil` in Go, so the JSON document `null` cannot be returned. Any other value, including `false`,
`0` and `""`, is serialized as JSON.

`router.listen(port)` serves the routes with `Bun.serve` (`port` defaults to
`$PORT`, else 3000; `router.fetch` is exposed to mount elsewhere) and returns each route's URL by name. `urls()`
returns the same map later, and `stop()` shuts the server down. In remote mode
the URLs are the deployed function URLs plus the route path (with `"iam"`
only signed calls can use them, so they are not links to hand to browsers); in
local mode they are this server's. Remote mode without deployed endpoints
throws. Path params stay as `{placeholders}`.

`router.fetch(name, { method, headers, body, query, params })` calls a route by name at its `urls()` address and returns the
`Response`. `method` defaults to the route's own (`GET` for a `"*"` route); an object or array `body` is sent as JSON; `query` is a record, a string or
`URLSearchParams`; `params` fills the `{placeholders}`. `POST`, `PUT` and `PATCH` carry `x-amz-content-sha256`, the SHA-256 of the body,
which CloudFront origin access control requires. Redirects are returned, not followed, calls time out after 60 seconds waiting to connect and receive response headers, not while reading the body (`timeoutMs` on the router changes it; a positive integer; passing `signal` in `FetchOpts` or `init` disables this timeout, so the signal alone bounds the call), and calls are not SigV4-signed, so
an `"iam"` function URL still answers 403. `router.fetch(request)` still serves a `Request`, as before.

`router.fetch(path, init)` is a client call to a registered route. `path` is a string starting with `/`:
a path with an optional query string, such as `"/items/42?x=1"`. The router owns the host, so an absolute URL
(`https://...`, `//host/...`, or any `URL` object) MUST NOT be passed and throws. The path is matched against the registered
routes in registration order, like the server does; no match, a malformed percent-encoding, or a `init.method` that no route
with that path has all throw. Without `init.method` the method is the matched route's (`GET` for a `"*"` route); when the path has routes for several
methods the call throws and asks for `init.method`, and a path with a `"*"` route accepts any `init.method`. `init` is a standard `RequestInit`. A string that does not start with `/`
is a route name (the form above). `router.fetch(request, server)` ignores everything after the `Request`, so `Bun.serve({ fetch: router.fetch })` works.

Where the call goes:

| Mode and deployed endpoints | Target | What is sent |
| --- | --- | --- |
| local | `listen()`'s origin plus the path; throws before `listen()` | the request as given, with the global `fetch` |
| remote, router served by a CDN (`endpoints.api` with `via: "cloudfront"`) | `https://<CDN domain>` plus the path | the request as given; `POST`, `PUT` and any request with a body get `x-amz-content-sha256` unless set; not signed |
| remote, router served by API Gateway (`cert`, or `endpoints.api`) | `https://<API domain>` plus the path | the request as given; no digest header; not signed |
| remote, no domain | the route's function URL from `endpoints.routes` | the invoke envelope through `request()`, like the router's own dispatch, SigV4-signed when the router is `"iam"` |

A domain always wins over function URLs. Site CDNs (`cdn`, `cdns` in the endpoints file) serve buckets, never routes, and are
not used. Endpoints files written before `via` was recorded are treated as API Gateway; run `cloudgear apply` again for
CDN-served routers. Calls to a function URL support only `method`, `headers` and `body` from `init`, and any other `init` field
throws; the function receives the parsed input, and the headers only on routes declared with `request: true`
(plus the `authenticate` header, as in dispatch). Other targets get the whole `init`, except that `redirect` is always `"manual"`, and a 60 second timeout for connect and response headers (not the body) unless `init.signal` is set.
Route names MUST NOT start with `/` or `\`, or look like a URL (`scheme://`); `url()` throws otherwise, and a name such as
`"users:list"` stays a name. `GET` and `HEAD` calls with a body throw. Bodies, including streams, are buffered in full so
the digest covers the exact bytes sent. The path form adds the digest on CDN targets for `POST`, `PUT`, `PATCH` and any
request with a body, and keeps a value the caller set; the name form always sets it on `POST`, `PUT` and `PATCH`, for any target.
Without `via`, an endpoints file counts as CDN-served when `api.url` ends in `.cloudfront.net`. A `URL` object MUST be
http(s) and carry a host, so it is always rejected; pass a string path.

For each
request the router either:

- **remote**: POSTs the input object to the route's deployed function URL
  (content type `application/vnd.cloudgear.invoke+json`) and relays the
  response. Function URLs come from `.cloudgear/endpoints.json` (found by
  searching up from the working directory to the nearest `package.json`),
  written by `cloudgear apply`, or from `$CLOUDGEAR_ENDPOINTS` (JSON) or
  `$CLOUDGEAR_ENDPOINTS_FILE`. A file with no routes means local mode, and `destroy`
  deletes the file.
- **local**: runs the function in-process. This is the default when no
  endpoints file exists, so `bun main.ts` works before anything is deployed.
  Force a mode with `new FunctionRouter("aws", { mode: "local" | "remote" })`.

#### Authentication

`authenticated: "iam"` (the default) deploys function URLs with
`AuthType: AWS_IAM`. `authenticated: "none"` deploys public URLs that anyone
can invoke, and `cloudgear generate` warns about it; `--invoker` is ignored
then. With `"iam"`, AWS rejects any request that
is not SigV4-signed by an allowed IAM principal before the function runs, so
unauthenticated traffic is never billed. In remote mode the router signs
each call with AWS credentials (service `lambda`, region taken from the
function URL's host). Credentials come from the standard AWS provider chain,
or from the `credentials` option:

```ts
new FunctionRouter("aws", {
  // a function returning { accessKeyId, secretAccessKey, sessionToken? }
  credentials: myCredentialsProvider,
  region: "eu-west-1", // only needed for URLs that are not *.lambda-url.<region>.on.aws
});
```

Whoever runs the router needs credentials, and its IAM principal MUST be
allowed to call the functions, either by naming it at generate time or by an
identity policy on it:

```sh
cloudgear generate main.ts --invoker arn:aws:iam::123456789012:role/my-app
# or attach lambda:InvokeFunctionUrl on the function ARNs to the caller's own policy
```

`--invoker` takes an IAM role or user ARN, an account root ARN, or a 12-digit
account id, and is repeatable. It adds a resource policy on each function; without it nobody but
principals with their own identity policy can call them.

Where the router runs:

- **Vercel (or any host outside AWS).** Browsers cannot sign requests, so
  frontend code calls your app (the router), never Lambda directly. Give the
  app AWS credentials with the least standing access: Vercel's OIDC
  federation into an IAM role is preferable to long-lived access keys (see
  Vercel's AWS OIDC documentation), and pass its credentials provider as
  `credentials`. Name that role with `--invoker`.
- **AWS (ECS, Lambda, EC2).** The default provider chain works; name the
  task or instance role with `--invoker`.
- **Static frontend on S3 behind CloudFront.** The page calls the router's own
  domain (a `Cert` handed to `FunctionRouter`, served through API Gateway; see
  Domains), or your app's URL that runs the router.

#### End-user authentication

IAM authenticates the router to the functions; to know which *user* is
calling the router, give it an `authenticate` hook. Every route requires it
unless the route is `{ public: true }`:

```ts
import { FunctionRouter, jwtAuth } from "@cloudgear/functions";

const router = new FunctionRouter("aws", {
  authenticate: jwtAuth({
    issuer: "https://cognito-idp.eu-west-1.amazonaws.com/eu-west-1_abc123", // or Clerk, Auth0, ...
    audience: "my-app-client-id",
  }),
})
  .url("GET", "/me", functions.me)
  .url("GET", "/health", functions.health, { public: true });

export function me(input: unknown, context: RequestContext) {
  return { user: context.auth?.subject };
}
```

`jwtAuth` verifies `Authorization: Bearer <jwt>` (or the bare token in
`header`, see Identity on the API domain) against the issuer's JWKS
(`<issuer>/.well-known/jwks.json`, or `jwksUri`), accepts only asymmetric
algorithms, and checks issuer, expiry and, when given, audience. Always set
`audience`: without it any token from the issuer is accepted. Missing or
invalid tokens get `401`; an unreachable JWKS endpoint gets `503`. Write your
own with `authenticate: (req) => Principal | null`, where a `Principal` is
`{ subject, claims }`.

Functions receive the result as the second argument, `context.auth`. The
router sends it inside the SigV4-signed call, and a function trusts it only
when `authenticated` is `"iam"`: with public URLs anyone could forge it, so
the adapter ignores it and `generate` warns if `authenticate` is set.
Everything you name with `--invoker` is trusted to assert identities.

Limits: `--reserved-concurrency <n>` caps each function's concurrent
executions (applied to every function; `0`/omitted leaves it unreserved).
Use it with care on new AWS accounts, whose total concurrency limit can be
very low. The router can also rate limit callers:

```ts
new FunctionRouter("aws", {
  rateLimit: { limit: 100, windowMs: 60_000, key: (req) => userIdFrom(req) },
});
```

Requests over the limit get `429` with `Retry-After`. Counters live in each
process's memory, so a serverless app with many instances enforces the limit
per instance; use it as a coarse guard, not as a quota. At most 10,000
clients are tracked and the oldest counters are dropped first, so flooding
with fake identities cannot exhaust memory (it can make a limited client's
counter reset). You MUST give a `key(req)` function, set `trustProxy: true`,
or set `trustedHops`. `trustProxy` takes the first (leftmost) `X-Forwarded-For`
address; enable that only behind a proxy that sets or overwrites the header,
because otherwise clients choose their own identity. Behind proxies that
append to the header (AWS ALB, API Gateway), set `trustedHops: n` instead: the
client is the nth entry from the right (`1` is the last entry, added by the
proxy nearest your app), which a caller cannot forge. If the header has fewer
than n entries, or the entry is empty, the key is the socket peer address
(`server.requestIP`, available when `Bun.serve` passes its server to
`router.fetch`), else the shared key `"unknown"`; the leftmost entry is never used then. The peer is normalized: port, brackets and zone ID are dropped, an IPv4-mapped address becomes its IPv4 form and IPv6 is compressed lowercase. Behind a proxy or load balancer where every client arrives from the proxy's socket address, a fallback hit puts all those clients in ONE bucket (the peer is the proxy), so the limit is shared; `trustedHops` and `trustProxy` need a correctly configured `X-Forwarded-For`. The same fallback applies when `trustProxy` finds no leftmost entry. `trustedHops` implies `trustProxy`.
The local router and `listen()` answer `413` (before authentication and routing, with a JSON body) for a body over 6 MB (6 × 1024 × 1024
bytes, the same limit in the Go and Python routers), answer `HEAD` from a `GET`
route without a body, and send `Allow` with a `405`. The Lambda and GCP handlers do the same: a path that a route matches with another method answers `405` with `Allow` (`HEAD` added when `GET` is declared, `*` routes left out), and an unmatched path answers `404`.

### Domains: certificates, CDN and API

A site and an API each get a domain of their own. Declare a `DNS` and a `Cert`
per domain, give one `Cert` to a `CDN` for the static site and another to the
router for its routes:

```ts
import { BlobStore } from "@cloudgear/blob";
import { DNS } from "@cloudgear/dns";
import { CDN, Cert } from "@cloudgear/cdn";
import { FunctionRouter } from "@cloudgear/functions";

const site = new BlobStore("aws", "://my-site", { path: "/web" }); // the static files
const siteDns = new DNS("gandi", "www.example.com", { zone: "example.com" });
const siteCert = new Cert("aws", siteDns);
const cdn = new CDN("aws", siteCert, { bucket: site });

const apiDns = new DNS("gandi", "api.example.com", { zone: "example.com" });
const apiCert = new Cert("aws", apiDns);

const router = new FunctionRouter("aws", { cert: apiCert })
  .url("GET", "/objects/{param}", functions.getObjects);
router.listen(); // { getObjects: "https://api.example.com/objects/{param}" }
```

`cloudgear apply` then:

- **Certificates:** requests an ACM certificate per `Cert`, writes its
  validation record through the `Cert`'s `DNS`, and waits until it is issued. A
  CDN's certificate is issued in `us-east-1`, where CloudFront needs it; the
  router's in the function region (the router's `region` option, else
  `--region`), which API Gateway needs.
- **CDN:** creates a CloudFront distribution for the CDN's domain with the
  bucket (under its `path`, if any) as its origin, allows only that
  distribution to read the bucket, and points the domain at it.
- **API:** creates an API Gateway HTTP API with one route per `.url(...)`
  (`GET /objects/{param}` and so on), each integrated with its function (payload
  format 2.0), allows API Gateway to invoke them, adds a `$default` stage, a
  regional custom domain with the router's certificate and an API mapping, and
  points the domain at it.

Deletes run in the opposite order, and a `create` that fails part-way keeps
what it made in state, so the next `apply` resumes from there. Functions keep
their IAM-protected function URLs, which the router uses in remote mode; the
API domain is a second, public way to reach them.

#### Serving the router through a CDN

A `CDN` serves either a `bucket` or a `router`. Passing the router puts its
routes behind CloudFront instead of API Gateway, on a `Cert` of their own:

```ts
const router = new FunctionRouter("aws", { authenticate: jwtAuth({ issuer, header: "x-auth-token" }) })
  .url("GET", "/items", functions.listItems)
  .url("GET", "/items/{id}", functions.getItem);
new CDN("aws", apiCert, { router });
```

`apply` creates a distribution for the CDN's domain whose origins are the
functions' IAM-protected function URLs. It signs requests to them with an origin
access control of type Lambda, adds one behavior per path (`/items/{id}` becomes
`/items/*`, and a literal path also gets its trailing-slash variant), and allows
only that distribution to call each function. Caching is off for these
behaviors, plain HTTP is refused (they are HTTPS only), and a path that matches
no behavior reaches the first function, which answers 404. A site `CDN` and a router `CDN` MAY coexist,
each with its own `Cert`.

| | API Gateway (`cert`) | CDN (`router`) |
| --- | --- | --- |
| Price | about $1 per million requests | within CloudFront's request pricing and free tier |
| Same path, different methods, different functions (`"*"` counts as a method of its own) | supported | refused unless `methodRouting: "function"` |
| `"*"` route | `ANY /path` | behavior allows `GET`, `HEAD`, `OPTIONS`, `PUT`, `POST`, `PATCH` and `DELETE` |
| Routes | up to 300 | about 25 distinct paths by default (a quota) |
| `POST` and `PUT` from clients | plain requests | MUST send `x-amz-content-sha256`, the SHA-256 hex digest of the body; `router.fetch` and `cdn.fetch` add it, so callers using them need not |
| `Authorization` header | passed through | replaced by CloudFront's signature; `jwtAuth` MUST read another header |
| Site and API on one domain | no | no; the CDN serves one or the other |
| Deploy time | seconds | minutes per distribution update |

Route changes reach CloudFront's edges over a few minutes, and requests for the
changed routes MAY get a 404 or a 5xx meanwhile. Moving a domain between `cert`
and a CDN stops at the old CNAME: remove that DNS record first, or use another
domain.

A router MUST NOT have both a `cert` and a CDN. With a CDN, functions are
called directly like with a `cert`: the router's `authenticate` hook and
`rateLimit` do not run (see the rules below), and `authenticated` MUST be
`"iam"`.

CloudFront routes by path only. When different functions serve the same path
for different methods, or a literal path such as `POST /items/new` hides methods
of the param path that covers it (`GET /items/{id}`), `cloudgear generate` stops
and lists the paths with the options. Give those paths one function that handles every method, serve the
router through API Gateway, or set `methodRouting: "function"` on the CDN:

```ts
new CDN("aws", apiCert, { router, methodRouting: "function" });
```

`methodRouting: "function"` routes every path with that one CloudFront Function, whether or not
paths are shared, so the distribution has no path behaviors besides the default one. That is also how
to keep a distribution to the 5 cache behaviors CloudFront's Free plan allows: without it each route
path is a behavior (one or two per route). The plan itself is chosen in the CloudFront console.

`apply` then publishes a CloudFront Function that picks the function by method
and path on every request (a `HEAD` request goes to the `GET` route unless the
path has a `HEAD` or a `"*"` route, and a `"*"` route yields to a specific method on the same path) and answers 404 for anything else. CloudFront charges
for its invocations (about $0.10 per million after 2 million free a month; check
current pricing) and every request pays a little latency. The function is created whenever
`methodRouting: "function"` is set, so every request to the distribution is one invocation. When
every route only reads (`GET`, `HEAD`, `OPTIONS`), the default behavior allows only those
methods and redirects `http` to `https`; with any write route it allows all methods and refuses `http`.

DNS providers (`new DNS(provider, domain, { zone })`): `"gandi"` (LiveDNS; set
`GANDI_TOKEN` to a personal access token, or the legacy `GANDI_API_KEY`) and
`"aws"` (Route 53; needs a public hosted zone named like the zone, with
credentials from the usual AWS chain; the region is `AWS_REGION`, then `AWS_DEFAULT_REGION`, then `us-east-1`). Credentials are read from the
environment when a record is written and are never stored in the config or
state. `zone` defaults to the last two labels of the domain (three for common
suffixes like `co.uk`); set it for anything else, and make it the zone that
actually holds the records (a delegated subzone shadows its parent). Each
state entry remembers its own DNS provider and zone, so removing the
declarations still cleans up through the right zone. A CDN's or router's
domain MUST be a subdomain of its zone, because the apex cannot be a CNAME.
Add a provider with `registerDnsDriver`, like blob drivers.

Route 53 returns a record name with each byte outside `a-z`, `0-9`, `-`, `_` and `.` as a three-digit octal escape, such as `\100` for `@`. The DNS drivers decode only the wildcard escape `\052`, so a record whose name holds any other escape is not matched by name and `get`, `upsert` and `remove` do not see it.

Rules the analyzer enforces:

- An app MAY declare any number of `DNS` and `Cert`s, one `DNS` per `Cert`,
  each assigned to a variable with literal arguments; two `Cert`s MUST NOT
  cover the same domain. Any number of `CDN`s with a `bucket`, at most one `CDN`
  with a `router`, and at most one router `cert`.
- Two CDNs, including a CDN that serves the router, MUST NOT share a `Cert`
  unless it is a wildcard; each serves its own domain. The router's own `cert`
  (API Gateway) MUST NOT be shared with any CDN and MUST NOT be a wildcard.
- A `Cert` needs neither: declare only `DNS` and `Cert` to get a validated
  certificate (it may then cover the zone apex). `new Cert(provider, dns, {
  region })` sets the region of a certificate that nothing uses; for a CDN it
  MUST be `us-east-1` and for the router it MUST be the function region.
- A `Cert` MAY be a wildcard: `new DNS("gandi", "*.example.com", { zone: "example.com" })`
  and a `Cert` on it. Every CDN on it then names the hostname it serves, one
  label under the wildcard, with the `domain` option
  (`new CDN("aws", wildcard, { bucket: files, domain: "files.example.com" })`),
  so several CDNs, including the router's, share one certificate, validated by a
  single CNAME. Each hostname gets its own distribution alias and CNAME record.
  A wildcard does not cover the apex (`example.com`) or deeper names
  (`a.b.example.com`), and a CDN on an exact `Cert` takes no other `domain`. A
  wildcard `Cert` cannot serve the router through API Gateway (its certificate
  lives in the function region, not us-east-1); use an exact `Cert` there. A
  hostname that already has a foreign record is found when its distribution is
  made, which is after the certificate is issued.
- An app MAY have several CDNs: one per static site, each with its own `Cert`
  (CDNs share a `Cert` only when it is a wildcard) and bucket, for example one for files and images,
  one for the frontend and one for an admin app, plus one more for the router
  (`{ router }`). Several CDNs MAY serve the same bucket, each under its own
  path. Each distribution has its own bucket-policy statement and is removed
  separately.
- `DNS`, `Cert` and `CDN` do nothing at runtime except report what `apply`
  deployed. `cert.status()` asks the provider (ACM, in the `Cert`'s region) and
  returns `{ state: "none" | "pending" | "issued" | "failed", id? }`.
  `cdn.status()` returns the same shape with `none`, `deploying` or `deployed`.
  `await cdn.url()` returns the distribution's own URL
  (`https://d111.cloudfront.net`; the custom domain is `cdn.domain`): it reads
  the entry for its own domain that `apply` writes into `.cloudgear/endpoints.json`
  (`cdn`, or `cdns` by domain once the app has several) and
  otherwise asks the provider (`CloudFront` by alias), and throws until the
  CDN is deployed. For a CDN that serves the router, the entry is `api` and
  `url()` returns `https://<cdn.domain>`, the host `router.fetch` calls, with no
  provider call.
- `await cdn.fetch(input, init)` is the global `fetch` aimed at the CDN: it
  resolves `input` against `cdn.url()` and returns the `Response`. Calls are
  not SigV4-signed, redirects are returned, not followed (`init.redirect` cannot
  change that), and calls time out after 60 seconds of connecting and waiting for response headers (not the body) unless `init.signal` is set.
  - Router CDN: `input` is a route name or a path, with the same rules and
    errors as `router.fetch` (the router MUST be a `FunctionRouter`). The method
    comes from the route (`GET` for a `"*"` route) unless `init.method` says
    otherwise. `POST`, `PUT`, `PATCH` and any request with a body get
    `x-amz-content-sha256` unless the caller set it, so callers need not send
    the digest.
  - Bucket CDN: `input` is the object path (`"/index.html"` or `"index.html"`).
    Only `GET` (the default) and `HEAD` are allowed and a body is refused. An
    absolute URL, or a `..` that climbs above the root, throws. No digest is
    added.
- Register drivers with `registerCertDriver()` and
  `registerCdnDriver()`, or use `CLOUDGEAR_CERT_DRIVER=memory` and
  `CLOUDGEAR_CDN_DRIVER=memory`. `status()`, `url()` and `fetch()` are for the app that
  deploys or serves from the router (a local process or Vercel). Inside a
  Lambda there is no endpoints file and its role cannot list distributions, so
  pass the URL in as configuration there.
- `examples/cdn-app` is a complete app: two domains, a CDN and a routed
  function with a `@policy`.
- A CDN's `router` MUST be the app's `FunctionRouter`, passed as a variable.
  `POST` and `PUT` routes make `generate` warn about the payload hash header.
- Requests on the router's domain reach functions directly, so the router's
  `authenticate` hook and `rateLimit` do not run for them. `generate` refuses
  a router that has a custom `authenticate` unless every route is
  `{ public: true }`, and warns about `rateLimit`. With
  `authenticate: jwtAuth({...})` the functions verify tokens themselves
  (see Identity on the API domain).
- A `dry` bucket is not created or deleted, but the CDN still adds one
  statement to its bucket policy (and removes it again), which `generate`
  warns about. The CDN's bucket policy statement only allows `s3:GetObject`
  under the site's path, for that one distribution; because it cannot list
  the bucket, a missing file is answered with 403 rather than 404. The bucket
  (or its `path`) is public through the CDN, so
  `generate` also warns when a function uses the same files.
- API Gateway routes are `METHOD /path` with `{param}` segments, as in
  `.url`. A route belongs to the one function it is registered with. HTTP APIs
  allow up to 300 routes, and the routes are open (`AuthorizationType: NONE`):
  protect them with `jwtAuth`, or keep the router off the public domain.
- Anyone can reach functions through the API domain with their own requests,
  so functions behind it never trust a caller identity (`context.auth` is not
  populated), and the router's invoke protocol still ignores method and path
  matching there. This is why a custom `authenticate` needs every route to be
  public.

#### Identity on the API domain

With a router `cert` and `authenticate: jwtAuth({...})`, `generate` reads the
literal settings (`issuer`, `audience`, `jwksUri`, `clockToleranceSeconds`,
`header`) and bakes the same verification into each function's bundle. Every
request, whether from a caller of the domain or from the router, then carries a
token that the function checks, and `context.auth` is the verified principal.
Rules:

- `header` defaults to `authorization` (`Bearer <jwt>`), which API Gateway
  passes through. Any other header holds the bare token (a `Bearer ` prefix is
  tolerated); the router forwards a non-`authorization` header on remote calls,
  because `Authorization` carries the router's own signature there.
- Options MUST be string, string-array or number literals.
- A function whose routes are all `{ public: true }` skips verification. A
  function with both public and protected routes is refused: give each its own
  function.
- A bad token gets 401, a JWKS outage 503. Functions still never trust a
  `context` sent in the request.
- HEAD requests are served by the GET route, without a body.

cloudgear never overwrites a DNS record it does not own: if a domain
already has a record pointing elsewhere, `apply` stops before the certificate
is requested, and `destroy` only removes a record while it still points at what
cloudgear created. A certificate's validation record is left in place on
destroy, because ACM shares it between certificates for a domain.

`cloudgear invalidate [path...]` clears a site CDN's cache (`/*` by default); the
router's distribution is not offered. An app with several CDNs needs
`--domain <cdn domain>` to say which one.
`BlobStoreWebSite`, below, uploads a site's files on `apply`; `invalidate` clears a CDN's cache afterwards.

Things that have not been checked against real services: all of the
CloudFront, ACM, API Gateway, Route 53 and Gandi calls are tested against
fakes only. The Gandi driver's URLs, authentication, field names, status codes
and TTL bounds were checked against Gandi's published LiveDNS reference
(api.gandi.net/docs/livedns), but never against a live account. The S3 origin
uses the regional bucket domain of the bucket's own `region` (see Regions).

### Runtime: `BlobStore`

`BlobStore` is a provider-neutral wrapper. It parses the URI, resolves the
physical location and implements the common methods (`get`, `getText`,
`getJson`, `exists`, `put`, `delete`, `list`) on top of a `BlobDriver`:

```ts
interface BlobDriver {
  get(key): Promise<Uint8Array | null>;
  put(key, data, contentType?): Promise<void>;
  delete(key): Promise<void>;
  list(prefix): Promise<string[]>;
  exists(key): Promise<boolean>;
}
```

`new BlobStore(provider, uri, { path })` confines a store to a key prefix
(`path: "/img-cache/"`): every key is stored under `img-cache/`, `list()`
strips it again, and `cloudgear generate` scopes the function's IAM policy to
that prefix (object access to `bucket/img-cache/*`, listing with an
`s3:prefix` condition). Two stores may share a bucket with different paths.
`path` MUST be a string literal. `store.url(key?)` returns
`https://<bucket>/<path><key>` for a bucket named after the domain that serves
it (`s3://assets.example.com`). The key's segments are URL-encoded but not
normalized (`a/../b` stays as written), the bucket is its physical name once
deployed, and nothing is requested. A CDN that serves a dotted bucket may fail
its HTTPS connection to S3 (not checked against real AWS); `generate` warns.
On AWS, a missing key in a prefix-scoped store may surface as `AccessDenied` instead of `null`, because S3 only
answers "not found" to callers that can list the whole bucket; this has not
been checked against a real bucket.

Drivers live in `ts/packages/blob/drivers/` and load on first use, so an app
only imports the SDK of the provider it uses. `aws` (`drivers/s3.ts`, needs
`@aws-sdk/client-s3`) is built in; add another with
`registerBlobDriver("gcp", (location) => new MyGcsDriver(location))`.
`uri` is `"://name"` or `"<scheme>://name"` (the scheme MUST match the
provider: `s3`, `gs`, `az`). `CLOUDGEAR_BLOB_DRIVER=memory` swaps in an
in-memory driver for local runs and tests.

`await store.client()` returns the provider's own client for the store (an `S3Client`
on `aws`, bound to the store's `region`, created on first use and then reused), for
calls the wrapper does not have, such as presigned URLs or multipart uploads. The
bucket is `store.location`, and with a `path` the key prefix is `store.path`: the client
does not add either. cloudgear cannot see what a client does, so a function that calls
`client()` is granted every access to the store, with a warning, unless `grant(store, ...)`
narrows it, and a method with a `@policy` cannot call it (the policy cannot bound the client).
The in-memory driver has no client, and `client()` throws there. The `aws` types come from
`@aws-sdk/client-s3`, which cloudgear installs.

Deployed functions find the physical store through the env var
`BlobStore.envVarFor(name)` (`CLOUDGEAR_BLOB_<NAME>`), which `cloudgear
generate` writes into the config and `BlobStore.location` reads.

### Static websites: `BlobStoreWebSite`

`BlobStoreWebSite` is a `BlobStore` that also serves a static website. Give it to a
`CDN` as its `bucket`, as you would a `BlobStore`.

```ts
import { BlobStoreWebSite } from "@cloudgear/blob";

const site = new BlobStoreWebSite("aws", `s3://web.${process.env.ENV_DOMAIN}`, {
  errorDocument: "404.html",
  files: { dir: "./dist", exclude: ["**/*.map"], cacheControl: [{ match: "assets/**", value: "public, max-age=31536000, immutable" }] },
  cors: [{ origins: [`https://web.${process.env.ENV_DOMAIN}`], methods: ["GET", "HEAD"], maxAgeSeconds: 3600 }],
});
```

- `indexDocument` defaults to `index.html` and `errorDocument` is optional. Apply sets the
  bucket's website configuration from them. Changing a site back to a plain `BlobStore`
  removes the website configuration and the CORS rules.
- `cors` takes rules with `origins` (`"*"` or `https://example.com`, with at most one `*`
  each), `methods` (`GET`, `HEAD`, `POST`, `PUT`, `DELETE`), `headers`, `exposeHeaders` and
  `maxAgeSeconds`. Apply replaces the bucket's CORS rules with them and removes them if you
  drop `cors`.
- `files` names the directory to upload (`./x` is relative to the setup file, any other path
  to the project root, and it MUST stay inside the project) with `include` and `exclude`
  globs, `prune` and `cacheControl` rules (the first matching glob wins). A glob matches a
  path inside the directory, such as `assets/**` or `**/*.map`; it MUST NOT start with `./`,
  `/` or `!`, and a plain `assets` matches only a file called `assets`. `generate` reads the
  directory and stores a hash of the files and their count in the config. A symbolic link
  that would be uploaded is an error; excluded ones are skipped.
- `files.buildCommand` is a one-line shell command (at most 4096 characters) that builds the
  directory. `generate` runs it from the project root, with its own environment and its
  output streamed, before listing the files; a non-zero exit fails `generate`. The command is
  stored in the config as `site_build_command` and MUST NOT run in `plan`, `check` or
  `apply`. `generate --no-build` skips it.
- Everything is literal, as for `BlobStore`; strings may use environment variables as
  elsewhere in `setup.ts`. The provider is `aws` or `gcp`; a GCS site is written
  `new BlobStoreWebSite("gcp", "gs://name", { options: { location: "us-central1" }, ... })`.
- `plan` and `apply` list the directory again and show `site files: N new, N changed, N
  removed` for each site bucket. If the directory no longer matches the hash `generate`
  stored, they stop and ask you to run `generate` again. Without `prune`, files the site no
  longer holds are kept and shown as "no longer in the site (kept)".
- `apply` uploads new and changed files (a file is changed when its content, content type or
  cache header changed) with `ContentType`, `CacheControl` and a `sha256` metadata entry. It
  records what it uploaded in state, so with `prune: true` it deletes only those keys and never
  objects it did not upload. Removing `files` from a site with `prune: true` deletes the files it
  uploaded. Unchanged files are not uploaded again, and a file changed in the bucket by someone
  else is not noticed.
- `destroy` deletes the files `apply` uploaded and then the bucket; it still refuses a bucket
  that holds other objects. A versioned bucket with uploaded files is refused before anything
  is deleted, because cloudgear cannot delete object versions; empty it yourself first.
- A bucket you import is recorded and never changed, so its website settings, CORS rules and
  files are not applied; the import says so.
- Setting these needs `s3:PutBucketWebsite`, `s3:DeleteBucketWebsite`, `s3:PutBucketCORS`
  and `s3:DeleteBucketCORS` for the deploying principal, plus `s3:PutObject` for the files and
  `s3:DeleteObject` for `prune` and `destroy`, on top of the bucket permissions `apply`
  already uses.
- On GCS the website settings are the bucket's `website` metadata (`mainPageSuffix` and
  `notFoundPage`) and the CORS rules are its `cors` metadata. GCS has one list of response
  headers, so a rule's `headers` and `exposeHeaders` are joined into it. An origin MUST be a full
  origin or `*` alone on GCS (`generate` refuses `https://*.example.com`). A dropped error page or
  CORS rule is cleared on the bucket, and uploads and deletes are retried. Files are saved with
  their content type, `cacheControl` and a `sha256` custom metadata entry. The bucket stays
  private (public access prevention is enforced) and cloudgear's CDN serves AWS buckets only, so
  the website metadata only matters if you make the bucket public yourself. A versioned GCS
  bucket gets versioning after its files are uploaded. The deploying identity needs
  `storage.buckets.update`, `storage.objects.create` and `storage.objects.delete` on top of what
  `apply` already uses.

### Scheduled functions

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
  environment variable (declare it with `env`, see Secrets), it sends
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

### Events: `@cloudgear/events`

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

### Provider options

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
| `@aws.CloudFront` | `price_class` (`PriceClass_100`, `PriceClass_200`, `PriceClass_All`; also the typed `priceClass: "PriceClass_100"` on the `CDN`), `default_root_object`, `web_acl` (`true` to keep the distribution's own, or a WAFv2 web ACL ARN in `us-east-1`) |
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
deployers for buckets and functions (see Google Cloud below). Nothing else on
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
  private needs a different design (see `docs/gcp-cdn.md`).
  `apply` creates a Certificate Manager certificate validated through a `_acme-challenge` `CNAME`
  written with the `DNS` driver (wildcards work), then a global address, a backend bucket with Cloud
  CDN enabled, a certificate map, a URL map, an HTTPS proxy and forwarding rule on port 443, an
  HTTP to HTTPS redirect on port 80, and an `A` record to the address. A record that already exists
  on the name stops `apply`. `destroy` removes what `apply` created, the `A` record only if it still
  points at the address, and the public binding only if `apply` added it. `invalidate` clears the
  cache through the URL map; `status`, `url()` and `check-dns` work for it.
  The CDN serves the bucket root only (no `path`), has no router origin, attached origins,
  `priceClass`, `webAcl` or `methodRouting`, and `DNS` can be `gandi` or `aws` (no Cloud DNS driver).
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
  - Schedules, a CDN and an API domain are not available on GCP.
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
- **Tested against fakes only.** The deployers are tested against stand-ins for
  Google's storage client and for the Cloud Functions and IAM calls, not against
  real GCP. The Cloud Functions field names and routes come from Google's own
  proto definitions. Things I could not verify: the service account
  creation call, the Cloud Run IAM route and the invoker role used for public
  access (`roles/cloudfunctions.invoker` and `roles/run.invoker`), the exact
  text of Google's errors while a new service account propagates, and whether an
  IAM condition on `resource.name` also limits listing. The first real `apply` is
  the real test.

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

## Secrets: `@cloudgear/secrets`

A function declares the secrets it reads, so IAM can grant exactly those and
nothing else:

```ts
import { FunctionRouter } from "@cloudgear/functions";
import { SecretStore } from "@cloudgear/secrets";

const store = new SecretStore("aws"); // SSM SecureString; { service: "secretsmanager" } is the alternative
const app = store.path("/cloudgear/myproject");

new FunctionRouter("aws")
  .url("POST", "/charge", "./charge.ts", { env: app(["STRIPE_KEY", "DB_URL"]) }) // process.env.STRIPE_KEY
  .url("POST", "/refund", "./refund.ts", { env: app({ API_KEY: "stripe-key" }) }); // API_KEY from secret "stripe-key"
```

`env:` takes `app([...names])` or `app({ ENVVAR: "secret-name" })`, on a route
or on the router. It MUST be literal: the analyzer never runs your code, so a
computed name is an error. At cold start the Lambda adapter reads the declared
secrets into `process.env` (a variable already set is never overwritten); a
failure answers `500` and is retried on the next request. The role gets
`ssm:GetParameter(s)` (or `secretsmanager:GetSecretValue`) on those exact
parameters only. `kms:Decrypt` is granted only for an explicit `kmsKey` (a key
id or ARN, never an alias).

A path ending in `/*` (`store.path("/cloudgear/myproject/*")`, passed as
`env: everything`) grants every secret under it, and so every secret added
later. It is allowed and SHOULD be avoided. The SSM grant is a prefix, so it
also matches deeper paths; cloudgear never writes secret names containing "/".

Secrets are read once per cold start, so a rotated value reaches a warm
function only after it restarts. They are in `process.env` before your handler
runs but after your module's top level has loaded, so read them inside
functions, not at import time.

Code that reads a secret itself calls `app("NAME").get()`: the environment
variable of that name first, then the store. Such a binding has no `env` and
only grants IAM.

Infrastructure setup uses the same references. `cloudgear apply` reads
`app("GANDI_TOKEN")` with the deployer's own credentials, the environment
variable of that name taking precedence; the value is never written to the
config, state or logs:

```ts
const dns = new DNS("gandi", "api.example.com", { zone: "example.com", token: app("GANDI_TOKEN") });
```

```sh
cloudgear secrets set --from-envfile .env.prod   # stores the declared names only
cloudgear secrets set STRIPE_KEY                 # value on stdin
cloudgear secrets list                           # ok / missing / unused, never values
```

`--from-envfile` refuses a file that git tracks, and one that git does not
ignore (`--allow-unignored` overrides the latter); `.env*` and `*.env` are in
this repository's `.gitignore`. A renamed binding (`{ API_KEY: "stripe-key" }`) is looked up in the file by
either name. Names in the file that nothing declares are
skipped with a warning (`--all` stores them under the only declared path, or
`--path`). SSM values are limited to 4096 characters, Secrets Manager's to
65536. Only the `aws` provider is supported; GCP is not implemented yet.

## Debugging

Set `CG_DEBUG=true` (also `1`, `yes`, `on`) to print debug lines on stderr,
each tagged `[cg:debug HH:MM:SS.mmm] scope: message {data}`; stdout is
unchanged and nothing is printed when it is unset. The variable is read on
every call, so it works for a local app and a deployed function alike. The Go CLI does not read it yet.

| Scope | What it logs |
| --- | --- |
| `dns`, `gandi`, `route53` | record operations (provider, zone, name, values) and Gandi's status codes |
| `blob`, `cert`, `cdn` | store operations (key and size), certificate and CDN status lookups |
| `router`, `lambda` | route matching, authentication outcome, rate limiting, remote calls (host, signed or not, status) and the Lambda adapter's request, verification and response |

Values under keys that can hold secrets or large payloads are replaced with
`[redacted]`: authorization and cookie headers, tokens, credentials, signatures,
sessions, passwords, Lambda environment variables, code, IAM and bucket
policies, request bodies, generic `Value`/`Input`/`Payload` fields and caller
claims; long strings, arrays and nested objects are shortened. What is still
logged, so do not put secrets there: blob object keys, bucket names, URLs,
ARNs, DNS record names and values (public data), the concrete path of a request
that matched no route, and error messages up to 300 characters (parse errors
are reduced to `SyntaxError: invalid input`). A matched request is logged by
its route template, so path parameters stay out. To debug a deployed function,
give it the variable (`functionOptions: { "env.CG_DEBUG": "true" }`) and read
its CloudWatch logs; adding the debug package changes every function's bundle,
so the first `apply` after upgrading redeploys all functions.

## `cloudgear generate`

Parses the app with the TypeScript compiler (it never executes it) starting
from the entry file and following imports:

| In code | Inferred (aws) |
| --- | --- |
| `new FunctionRouter("aws").url(method, path, fn)` | one `@aws.Lambda` per distinct `fn`, behind an IAM-protected function URL |
| `new BlobStore("aws", "://myblob")` | `@aws.S3` bucket `myblob` |
| `store.get/getText/getJson(...)` inside `fn` | `s3:GetObject`, `s3:ListBucket` (S3 answers 403 instead of "not found" without it) |
| `store.exists(...)` | `s3:GetObject`, `s3:ListBucket` |
| `store.put(...)` | `s3:PutObject` |
| `store.delete(...)` | `s3:DeleteObject` |
| `store.list(...)` | `s3:ListBucket` |

### Environment variables in `setup.ts`

Domains, DNS zones, bucket URIs and paths, and string options such as `region`
MAY be read from the environment, so one `setup.ts` serves every environment:

```ts
const domain = process.env.ENV_DOMAIN!;               // also Bun.env / import.meta.env
const dns = new DNS("gandi", `api.${domain}`, { zone: process.env.ENV_ZONE! });
const bucket = new BlobStore("aws", "s3://web." + domain);
```

`generate` resolves these from the shell, or from `--env-file <file>`, and
writes the resolved values to `cloudgear.prototxt`. The shell wins over the
file, including a variable the shell sets to an empty string.

It accepts string literals, templates, `+`, `??` / `||` defaults, `as` and `!`
wrappers, and `const` variables declared in the same file (imported constants
are not followed). An unset or empty variable is treated as unset: it takes
the `??` / `||` default, and without one `generate` fails naming the variable
and the line. A default never hides a left side that cannot be analyzed;
that is an error. Anything else that cannot be known without running the code
is rejected.

`cloudgear.prototxt` holds the resolved values and is normally committed, so
you MUST NOT read credentials into these fields, and you MUST run `generate`
with the same variables for each environment. `--env-file` applies to
`generate` only.

`BlobStore` methods map to provider-neutral accesses (`read`, `write`,
`delete`, `list`) in `BLOB_OPERATIONS`; `cli/internal/providers` maps those to each
provider's permissions.

Permissions are traced per function through every local function, method,
constructor and variable initializer it reaches, across files. A store
passed around as a value (an argument, an alias) gets every operation
granted, with a warning. A store used at module level, outside any
function, gets no inferred permission and a warning.

For access the analyzer cannot trace, declare it inside the function:

```ts
import { BlobStore, grant } from "@cloudgear/blob";

export async function viaRepo() {
  grant(store, "read"); // "read" | "write" | "delete" | "list"; a no-op at runtime
  return repo.read(); // store reaches repo through a constructor
}
```

When a function calls `grant(store, ...)`, that store is no longer widened
to every operation for being passed around; the granted accesses (plus any
direct calls) are used instead.

Alternatively declare a function's permissions with `@policy`, a method
decorator. TypeScript decorates class members, so the routed function is a
method of a class, either `static` on an exported class or an instance method
reached through an exported instance (`export const api = new Api(...)`, routed
as `api.read`; the receiver MUST be that exported variable itself, not an alias
or property, and the instance MAY live in another module; with several
instances of one class, each routed method belongs to one):

```ts
import { BlobStore, permissions, policy } from "@cloudgear/blob";

export class Local {
  @policy(bucket, { permissions: [permissions.Get, permissions.Put, permissions.List] })
  static async getObjects({ param }: { param: string }) { /* ... */ }
}
router.url("GET", "/objects/{param}", Local.getObjects);
```

The policy is the guard: those are exactly the function's permissions on that
store (even if unused), and `generate` fails if the function's code needs more
(for example calls `put` without `permissions.Put`), or passes the store to a
helper, which it cannot follow (declare `grant(store, ...)` inside to say what
the helper does). `permissions` are
`Get`, `Put`, `Delete` and `List` (`exists` needs `Get` and `List`); the store
and the list MUST be literal. It is a no-op at runtime.

Requirements the analyzer enforces:

- Exactly one `FunctionRouter` per app; provider, method and path MUST be
  string literals. `.url(...)` calls MUST be on the router variable or a
  chain from it (variables holding a chain result are followed); passing
  the router to a function, or exporting it, is rejected.
- A routed function MUST be a named, exported function (declaration or
  `const` arrow) in your project, or a method of an exported object
  (`export const local = { getObjects(input) { ... } }`), so it can be
  bundled on its own. Methods are bundled bound to their object, so `this`
  works. The routed function may share a module with the router: inside
  Lambda `listen()` does nothing.
- `new BlobStore(...)` MUST be assigned to a variable, with literal arguments
  (including the options' `path`); it MAY use any provider (see Hybrid clouds).

Directives go in a comment on the declaration line or the line above it:

- `// cloudgear: dry`: the resource already exists; cloudgear never creates,
  updates or deletes it. Its physical name is the URI name.

Each function is bundled with `Bun.build` into
`.cloudgear/build/<name>/index.mjs`: the function's module, its whole import
tree and the `node_modules` it reaches, wrapped in the router's provider's
handler adapter (Lambda for `aws`, a Cloud Functions HTTP function for `gcp`).
Bundles target Node.js.

The output is `cloudgear.prototxt`, protobuf text format for the
`cloudgear.config.v1.Config` message in `proto/cloudgear/config/v1/config.proto`. This is
`examples/router-app`, cut down to one resource and one function:

```
# proto-file: cloudgear/config/v1/config.proto
# proto-message: cloudgear.config.v1.Config
# Generated by `cloudgear generate`. Do not edit by hand.

project: "router-app"
provider: "aws"
resource {
  name: "myblob"
  type: "@aws.S3"
  physical_name: "myblob"
  dry: true
  source: "server/api.ts:6"
}
function {
  name: "foo"
  type: "@aws.Lambda"
  physical_name: "router-app-foo"
  runtime: "nodejs22.x"
  memory_mb: 256
  timeout_s: 10
  source {
    file: "server/api.ts"
    export: "foo"
    input_type: "types.FooInput"
  }
  route {
    method: "POST"
    path: "/foo/{param}"
    name: "createFoo"
  }
  bundle {
    path: ".cloudgear/build/foo/index.mjs"
    sha256: "..."
  }
  permission {
    resource: "myblob"
    path: ""
    action: "s3:PutObject"
  }
  env {
    key: "CLOUDGEAR_BLOB_MYBLOB"
    value_from: "myblob"
  }
  reserved_concurrency: 0
}
authenticated: "iam"
```

#### A finished zip, a handler and an architecture

A function entry can name a finished zip instead of a script bundle. This is for handlers that are not
TypeScript (polymorph's `docs/foreign-handlers.md` proposes how a setup declares one); `cloudgear generate` does not
write these fields yet, and it rewrites the whole config, so running it drops a function you added by hand (the
header of a generated config says not to edit it); `plan` and `apply` honor the fields in a config you write:

```
function {
  name: "report"
  type: "@aws.Lambda"
  runtime: "provided.al2023"
  handler: "bootstrap"
  architecture: "arm64"
  source { file: "report" export: "main" }
  bundle { path: "bin/report.zip" sha256: "..." archive: true }
  ...
}
```

`source` is required by the decoder and is only a label for an archive function.

- With `archive: true` the Lambda driver uploads the zip as it is, instead of wrapping a script as `index.mjs`.
  The zip MUST contain whatever the runtime needs (for `provided.al2023` an executable `bootstrap`; cloudgear's zip
  writer never sets an executable mode, so the user builds the zip). The function MUST NOT have `include`, and it
  MUST have a `handler`.
- `sha256` is the SHA-256 of the zip file. It is checked when the function is created or updated, as for a script
  bundle, so a changed file is caught after earlier resources were applied.
- A zip is uploaded in the request, which Lambda limits to 50 MB; cloudgear has no S3 upload path, so a larger zip
  fails at AWS, after earlier resources were applied.
- A function from a finished zip does not get the `NODE_OPTIONS` variable that script bundles get.
- Removing `architecture` from the config puts the function back on `x86_64`, Lambda's default.
- A new `handler` is a configuration change; a new `architecture` (`x86_64` or `arm64`) is a code change, because
  Lambda sets the architecture with the code. A script bundle can set `architecture` too and keeps `index.handler`.
- `cloudgear import` of a function whose handler differs from the config's says so in a note.
- Only `@aws.Lambda` takes these fields; `plan` refuses them for a Cloud Function.

### Environment variables the code reads

`cloudgear generate` also scans what each function's code reads from the
environment (`process.env.X`, `process.env["X"]`, `Bun.env.X`, `import.meta.env.X`
and destructuring), and does two things with it:

- It adds each variable to `local.env` beside the config (`--local-env <file>` picks
  another file, relative to the current directory, and the directory is created if missing;
  `--no-local-env` skips it and wins over `--local-env`). A required variable gets a line `NAME=`;
  an optional one a commented line `# NAME=`. Variables the platform sets (`AWS_*`,
  `TZ`, `NODE_ENV` and the like) and ones cloudgear sets for the function are left out.
  The file is created if it does not exist. Existing lines are never changed or removed,
  and a name that already appears, even commented out, is not added again. It is meant for
  local development and holds names only until you fill in values, so keep it out of the
  repository.
- It fails when a required variable reaches the function by no route (see below), after
  writing the config and `local.env`, and lists each variable with the function and files that
  read it. `--allow-missing-env` generates anyway. A variable counts as provided when cloudgear
  sets it (`resource`), a `functionOptions` entry sets it (`option`), a secret binding names it
  (`secret`), a `/*` secret path may hold it (`secret-wildcard`) or the platform sets it
  (`platform`). A value in `local.env` does not count: deployed functions never read that file.

An older `cloudgear.env.json` beside the config is deleted by `generate`.

- The scan follows the code the function runs: its body, what that calls
  (including helpers in other project files), and the top-level code of every
  project file it imports, which runs when the function loads. Other functions
  that merely share its file are not included. A dynamic `import("./x.ts")` with a
  literal specifier is followed, and counts all of that file. `node_modules`,
  `require()`, a computed `import(name)`, a specifier that does not resolve to a project
  file, and type-position `import("x")` are not followed. `process.env`, `Bun.env`,
  `globalThis.process.env`, `import.meta.env`, casts, and one-step aliases
  (`const env = process.env`) are understood.
- A variable is `required` unless every read has a fallback (`?? x`, `|| x`,
  `??=`), is compared (`=== "production"`, `!== undefined`), is a presence check
  (`if (process.env.X)`, `Boolean(...)`, `typeof`, `?.`) or has a destructuring
  default. A check that throws or exits (`if (!process.env.X) throw ...`) makes it
  required. Assigning or deleting a variable is not a read. `provided` says how it reaches the function: `resource`
  (set by cloudgear), `option` (`functionOptions: { "env.X": "..." }`), `secret`
  (an `env` binding), `secret-wildcard` (a `/*` path may hold it), `platform`
  (`AWS_*`, `LAMBDA_*`, `TZ`, `NODE_ENV`, `CI` and the like) or `null`.
- A variable the code tolerates being unset in a way the scan cannot see (for
  example one passed to a library that accepts `undefined`) is listed in the
  router's `optionalEnv: ["SENTRY_DSN"]` (string literals), so it is no longer
  required. A conversion before a fallback (`Number(process.env.X) || 0`) is
  already optional.
- A computed read (`process.env[name]`) or a spread is warned about by `generate`;
  those variables cannot be listed or checked.
- `cloudgear apply` refuses to deploy while a declared secret is not stored (see
  `cloudgear secrets list`). Pass `--skip-env-check` to deploy anyway. Checking that
  secrets are stored needs list access to the store (`ssm:GetParametersByPath` for SSM,
  `secretsmanager:ListSecrets` for Secrets Manager, and `kms:Decrypt` for a named key);
  without it `apply` explains and suggests the flag.

**DNS check.** `cloudgear check-dns` (which `apply` runs first) looks up public DNS for what the plan creates or changes. It blocks
when a CDN or API host that is about to be created already resolves to something (a wildcard record that answers for
any name is ignored), and when neither the DNS zone of a CDN, API or certificate nor any parent of it has name servers.
A lookup that fails (timeout, no resolver) is a warning, not a block. It is skipped when a `CLOUDGEAR_*_DRIVER` fake is set. Pass
`--skip-dns-check` to deploy anyway.

#### Deploy-time references: env`NAME`

`env` throws when the variable is unset. Module-level code runs inside the deployed function too, so a handler that uses a `BlobStore` whose URI contains `env` MUST receive that variable in its runtime environment, or it fails at cold start.

A `cloudgear.prototxt` generated before this feature that contains a literal `${` MUST be regenerated: the loader now reads `${NAME}` as a reference and `$${` as a literal `${`.

`process.env.X` is read by `generate` and its value is written to `cloudgear.prototxt`. For a config that is
committed and MUST NOT carry a domain, account or bucket name, use the `env` tag from `@cloudgear/core`:

```ts
import { env } from "@cloudgear/core";

const domain = env`ENV_DOMAIN`;
const dns = new DNS("gandi", `web.${domain}`, { zone: env`ENV_ZONE` });
const bucket = new BlobStore("aws", `s3://web.${domain}`);
```

`generate` keeps `web.${ENV_DOMAIN}` in the config and needs no value. The tag takes a plain variable name
(letters, digits and `_`, not starting with a digit), and it MUST be the `env` that `@cloudgear/core` exports
(an alias is fine). It works in DNS domains and zones, BlobStore URIs, `region` options and `SecretStore.path`.
A DNS domain that uses `env` MUST be given an explicit `zone`.

Every command that loads the config (`plan`, `apply`, `import`, `destroy`, `check-dns`, `secrets`, `invalidate`
and the attached-origin sync after `import`) replaces each `${NAME}` inside a quoted string from the shell, and
fails naming every variable that is unset or empty. It then checks what only the values show: a host name MUST
be lowercase without a trailing dot, a domain MUST be inside its zone, a region MUST look like `eu-west-1`, a
secret path MUST be a valid path and an S3 bucket name MUST be valid. The state and the printed plan hold the
replaced values.

`generate` writes any other `${` it finds in a value as `$${`, and replacing turns `$${NAME}` back into a
literal `${NAME}`, so a command or header that contains `${HOME}` is unaffected. At run time under Bun, `env`
returns the variable's value and throws when it is unset. The Go CLI implements `env`; the TypeScript CLI does not.

## `cloudgear plan` / `apply` / `destroy`

State lives in `.cloudgear/state.json` next to the config. `plan` compares
the config to state:

```
      = @aws.S3 myblob (dry: assumed to exist, not managed)
      + @aws.S3 cloudgear-example-archive
      + @aws.Lambda foo
      ~ @aws.Lambda getFoo (code, permissions)
```

Function updates are split into `code` (bundle hash), `config` (runtime,
memory, timeout, env) and `permissions`, and only the affected API calls are
made. Changing a physical name is a replace. `apply` asks for confirmation
(skip with `--auto-approve`), saves state after every step so a failure keeps
what succeeded, and writes `.cloudgear/endpoints.json` for the router.

### Permissions

`cloudgear plan --permissions` (also accepted by `apply` and `destroy`) prints, after the plan, the access each
function gets, as a change from what the state holds. A new function lists everything with `+`, a
removed one lists everything with `-`, an unchanged one lists its access without a mark, and a
changed grant shows `~` with the actions added (`+s3:PutObject`) or removed (`-s3:PutObject`).

```
Permissions (+ granted, - revoked):
  ~ @aws.Lambda getFoo
    ~ @aws.S3 assets under "img/": s3:GetObject, s3:ListBucket, s3:PutObject  [read, write, list] (+s3:PutObject)
    - @aws.S3 uploads: s3:PutObject  [write]
    + secret ssm /app/STRIPE_KEY as STRIPE_KEY
```

- A bucket line names the store, the key prefix the grant is limited to, the provider actions, and
  the intents those actions cover. A GCS bucket also lists the predefined role that `apply` will
  grant (`roles/storage.objectViewer on bucket assets under "img/"`). Secret bindings (with their
  region and KMS key), X-Ray tracing and the actions of policies declared with `Policy` are listed
  too. Entries for the same store and path are merged, as `apply` grants them together.
- A function replaced because its physical name changed shows `-/+`: the old grants as `-`, the new
  ones as `+`. A function that was only half applied is compared with the access it had before. An
  imported function's access is not managed, so it shows no change, and one that leaves the config
  is forgotten without revoking anything. A GCS permission no predefined role covers is shown as
  `! No GCS role covers ...` on its function (`apply` refuses it).
- The intents are what the analyzer infers from the calls on a store (`get`, `getText` and `getJson` read,
  `put` writes, `delete` deletes, `list` lists, `exists` reads and lists), and the schema declares
  the same operations. Each provider maps an intent to its own actions:

| Intent | `aws` (S3) | `gcp` (GCS) |
| --- | --- | --- |
| `read` | `s3:GetObject`, `s3:ListBucket` | `storage.objects.get` |
| `write` | `s3:PutObject` | `storage.objects.create` |
| `delete` | `s3:DeleteObject` | `storage.objects.delete` |
| `list` | `s3:ListBucket` | `storage.objects.list` |

- Only what the config describes is shown; nothing is read from the cloud. On GCS a `-` line is
  removed only if cloudgear granted it, since `apply` removes just the bindings it recorded. A function
  with no access shows `no permissions`.

If a deploy step fails part-way through creating a function, what that call
created is rolled back. Deleting a bucket that still has objects fails with a
message instead of emptying it.

On AWS each function gets an IAM role (`AWSLambdaBasicExecutionRole` plus an
inline policy with the inferred S3 permissions), a Lambda function and a
function URL with `AuthType: AWS_IAM`. Credentials come from the standard AWS
SDK chain.

#### Tags

Every AWS resource `apply` creates (bucket, IAM role, function, schedule rule,
certificate, distribution, API and API domain) is tagged:

| Tag | Value |
| --- | --- |
| `cloudgear:managed-by` | `cloudgear` |
| `cloudgear:version` | the cloudgear version that created it |
| `cloudgear:project` | the config's project |
| `cloudgear:env` | `--env`, when given (for example `prod`) |
| `cloudgear:author` | `--author`, else `git config user.name`, else `$USER` |
| `cloudgear:resource` | the resource's logical name |

`--tag key=value` (repeatable) adds more; `cloudgear:` and `aws:` keys are
reserved. Values are sanitized to what AWS accepts. Tags are set when cloudgear
creates a resource: resources that already exist are not retagged, and a tag
change alone is not a planned change. Remove the resource or tag it yourself to
update it. A distribution's origin access control and edge function cannot be
tagged.

Tags need extra IAM permissions for the deploying principal: `s3:PutBucketTagging`,
`iam:TagRole`, `lambda:TagResource`, `events:TagResource`,
`acm:AddTagsToCertificate`, `cloudfront:TagResource`, and `apigateway:POST` on
`/tags/*`. A missing one fails the create (a bucket whose tagging fails is
deleted again). `cloudgear:author` holds a person's name, readable by anyone
who can list tags, and appears in billing exports; pass `--author ci` to
avoid that. A tag key is up to 128 characters of letters, digits, spaces and
`+ - = . _ : / @`, and a resource takes at most 50 tags.

`cloudgear:managed-by` is also how the AWS Lambda MCP server finds the
functions: `.mcp.json` runs `awslabs.lambda-tool-mcp-server` with
`FUNCTION_TAG_KEY=cloudgear:managed-by` and `FUNCTION_TAG_VALUE=cloudgear`, so
only cloudgear's functions become tools. It uses the AWS credentials and
`AWS_REGION` of the environment it starts in.

#### Regions

The deploy region is the router's `region` option, else `--region`, else
`$AWS_REGION` or `$AWS_DEFAULT_REGION`. A `BlobStore` can pass its own
`region` (`new BlobStore("aws", "://data", { region: "eu-west-1" })`) to live
elsewhere; the CDN then reads it from that region. Both options MUST be string
literals, since `cloudgear generate` reads them. A bucket cannot move between
regions: changing `region` on an existing bucket fails the apply.

## Remote state

By default state is the local file `.cloudgear/state.json`. To share it between
machines or CI, keep it in S3 with `--state` or the `CLOUDGEAR_STATE`
environment variable (the flag wins):

```sh
cloudgear apply --state s3://state.example.com/my-app/
CLOUDGEAR_STATE='s3://state.example.com/my-app?region=us-east-1' cloudgear plan
```

The location is `s3://<bucket>/<prefix>`. The trailing slash is optional, the
prefix MAY be empty, bucket names MAY contain dots, and `..` is rejected. The
bucket's region is the `?region=` parameter, else `$AWS_REGION`, else
`$AWS_DEFAULT_REGION`, else the AWS SDK's own resolution; credentials come from
the standard AWS chain. Without `--state` and `CLOUDGEAR_STATE`, nothing about
state changes.

### The bucket

cloudgear does not create the state bucket; you MUST create it first. It
SHOULD have versioning enabled (so a bad write can be rolled back), default
encryption, and Block Public Access on. A later release adds a command that
checks these settings. The credentials need:

| Permission | On |
| --- | --- |
| `s3:GetObject`, `s3:PutObject`, `s3:DeleteObject` | `arn:aws:s3:::<bucket>/<prefix>*` |
| `s3:ListBucket` | `arn:aws:s3:::<bucket>` |

`s3:ListBucket` lets a missing object answer "not found" instead of "access
denied". cloudgear sends no encryption header, so the bucket's default
encryption applies. When that is SSE-KMS, the credentials also need
`kms:Decrypt` and `kms:GenerateDataKey` on the key. The client follows region
redirects, so a wrong `?region=` still works.

### What is stored

`<prefix>` is the path of the location with a trailing slash (empty for a
bucket root), so `s3://state.example.com/my-app/` stores `my-app/state.json`.

| Key | Content |
| --- | --- |
| `<prefix>state.json` | the state, the same JSON as the local file |
| `<prefix>endpoints.json` | what `apply` writes to `.cloudgear/endpoints.json`, uploaded after every `apply` and `destroy` |
| `<prefix>state.lock` | the lock, present only while a command runs |

The remote is the source of truth: it is never read from the local copy. After
each successful remote read or write, `.cloudgear/state.json` is rewritten as a
cache for local tooling, and `.cloudgear/state.remote.json` records which
location it came from and a sha256 of what was written. This also happens for
the read-only commands (`plan`, `check-dns`, `invalidate`), which therefore
rewrite the cache and the marker.

While the marker exists, running without `--state` in that directory is refused
(`this directory uses remote state at ...`) so local state cannot diverge from
the remote by accident. Delete the marker to go back to local state.

A cache that no longer matches the recorded sha256, or that came from another
location, is never replaced silently: cloudgear keeps a copy next to it as
`state.json.pre-remote-<timestamp>` (earlier copies are never overwritten). The
same copy is made before a cache that was mirrored from a remote state that has
since been deleted is replaced.

### Concurrent writes

`apply` saves after every step. Each save is conditional on the object's ETag
from the last read or write (`If-Match`, or `If-None-Match: *` when there was no
state yet), so a write based on stale state fails with `state changed remotely
since it was read` and never overwrites another run's changes. A write that
reached the bucket although its answer was lost is recognised (the stored state
equals what was sent) and not reported as a conflict. A state deleted remotely
since it was read fails with `state was deleted remotely since it was read`.

If a save fails during `apply` or `destroy`, resources created or deleted by the
steps before it are missing from the remote state. cloudgear then writes the
in-memory state to `.cloudgear/state.json.unsaved.<timestamp>` (a second failure
never overwrites the first) and the error says what to do: inspect that file,
store it with

```sh
cloudgear state push --force --from .cloudgear/state.json.unsaved.<timestamp> --state s3://state.example.com/my-app/
```

and MUST NOT run `apply` again before that. A successful push removes the file.
While such a file exists, `apply`, `destroy` and `import` refuse to run unless
`--ignore-unsaved` is passed. For `import`, which changes only state, running
the command again is enough.

### Locking

`apply`, `destroy`, `import` and `state push` take a lock before they read
state and release it when they finish or fail. `plan`, `check-dns`,
`invalidate`, `state pull` and `state show` are read-only and take no lock. The
lock is `<prefix>state.lock`, created with `If-None-Match: *`, holding a random
id, `user@host`, the command, the start time and the pid. A second run fails
with:

```
state is locked by ana@laptop since 2026-01-01T10:00:00.000Z (command apply); if that run is dead, run cloudgear state unlock --force
```

Release deletes the lock only when its id is still the one this run wrote, and
gives up after 10 seconds, aborting the request. A release that finds the lock
already removed or taken over by another run says so and leaves it alone. A
release that fails prints `lock not released` and
the way out, and never hides the error that ended the run. Locks are never
broken automatically.

The first `SIGINT` or `SIGTERM` makes `apply` finish and save the step in
progress, then stop and release the lock; at the confirmation prompt it cancels.
A second signal exits at once and leaves the lock in place. If a run was killed
without releasing (`SIGKILL`, a lost machine), check that it is gone, then
remove the lock:

```sh
cloudgear state unlock --state s3://state.example.com/my-app/          # prints the holder, refuses
cloudgear state unlock --state s3://state.example.com/my-app/ --force  # removes the lock
```

`unlock --force` deletes only the lock it read; if another run took the lock in
between, it fails instead.

### Migrating local state

When the remote has no state and a local `.cloudgear/state.json` with entries
exists, `plan` warns, and `apply`, `destroy` and `import` refuse, because they
would plan to create everything again. Upload the local state once:

```sh
cloudgear state push --state s3://state.example.com/my-app/
```

`--allow-empty-remote` overrides the refusal. The same applies when the remote
state was deleted after this directory mirrored it.

`push` takes the lock, checks the file's project and provider against the
config, uploads `state.json` (and `endpoints.json` when present), and refuses
when the remote already holds state unless `--force` is given. `--from <file>`
pushes another file. When a local file differs from the remote on the first
remote read, cloudgear warns, keeps the local copy as
`.cloudgear/state.json.pre-remote-<timestamp>`, and never changes the remote.

### `cloudgear state`

| Command | Does |
| --- | --- |
| `state pull` | downloads `state.json` and `endpoints.json` into `.cloudgear/` |
| `state push [--force] [--from <file>]` | uploads the local state (or the file), under the lock |
| `state unlock --force` | removes the lock after printing who held it |
| `state show` | prints the location, entry count, version (ETag) and lock holder; no state content |

All of them need `--state` or `CLOUDGEAR_STATE`.

## Databases: `@cloudgear/database`

`Database` declares a managed Postgres database. Constructing it does nothing;
`cloudgear apply` creates it; an existing Neon project of the same name is
refused until `cloudgear import` adopts it. Neon and aws (RDS for PostgreSQL) are the providers.

```ts
import { Database } from "@cloudgear/database";

new Database("neon", "tranquilo-app", { region: "aws-us-east-1", postgres: 17 });
```

| Option | Meaning |
| --- | --- |
| `region` | Neon region id such as `aws-us-east-1`. Omit it to accept the existing project's region |
| `postgres` | Postgres major version: 14, 15, 16 or 17 |
| `allowDestroy` | Lets `cloudgear destroy` delete it; the default `false` makes destroy refuse |

### aws (RDS)

```ts
new Database("aws", "main", { postgres: 16, size: "small", network: vpc });
```

| Option | Meaning |
| --- | --- |
| `postgres` | Postgres major version: 14, 15, 16 or 17 |
| `size` | One `db.t4g` instance: `micro` (default), `small` or `medium` |
| `network` | A `Network` (see `@cloudgear/network`); omit it for the default VPC |
| `allowDestroy` | As for Neon |

- The name starts with a lower case letter and has up to 40 lower case letters, digits or single `-`; the instance is named `<project>-<name>`.
- It is created in the router's region, so `region` is for Neon only and `size` and `network` for aws only.
- The Go CLI plans it (`@aws.RDS`). Creating the instance needs an RDS driver, which the Go CLI does not have yet. As for Neon, cloudgear never reads or stores the connection string.

The first argument after the provider is the Neon project name, used as is.

- **Credentials:** set `NEON_API_KEY` to a personal API key from the Neon
  console. cloudgear MUST NOT store it, and reads it only from the environment.
- **Connection string:** cloudgear never reads, prints or stores it. You MUST
  put it where your functions read it, for example with `cloudgear secrets set`.
- **Import, not apply, adopts:** if a Neon project already has the name, `apply`
  refuses to create another and points to `cloudgear import --all` (or
  `cloudgear import @neon.Database db.<name>`), which adopts it. A lost response
  or timeout after a successful create can leave a project that state does not
  track; `cloudgear import` is the recovery. Two projects with the same name is
  an error. An adopted project whose region or Postgres version differs from the
  code is reported, because Neon cannot change either in place. Adopting never
  records `allowDestroy`; the next `apply` does.
- **Destroy:** a database is deleted only if the applied config had
  `allowDestroy: true`. `destroy` and `apply` check this before changing
  anything, so a refusal leaves every resource as it was. To remove a
  database, set `allowDestroy`, run `apply`, then delete the declaration and run
  `apply` again. A project deleted in the Neon console is not handled: remove
  its entry from `.cloudgear/state.json` by hand.
- **Limits:** only projects in your personal Neon account are listed and
  created; organization-owned projects are not supported yet. Calls are not
  retried, so a rate limit stops the command without side effects and you can
  run it again.

## Image registries: `@cloudgear/registry`

`Registry` declares a container image repository. Constructing it does nothing;
`cloudgear apply` creates it, or adopts the one that already has the name. AWS
(ECR) is the first provider.

```ts
import { Registry } from "@cloudgear/registry";

new Registry("aws", "tranquilo/web", { immutableTags: true });
```

The second argument is the repository name, used as is (2-256 lowercase
letters, digits, `.`, `_`, `-`, with `/` between words).

| Option | Default | Meaning |
| --- | --- | --- |
| `scanOnPush` | `true` | Scan images for known vulnerabilities when pushed |
| `immutableTags` | `false` | Forbid moving a tag to another image |
| `keepUntaggedDays` | `14` | Expire untagged images after this many days (1-365); `false` leaves lifecycle policies alone |
| `allowDestroy` | `false` | Lets a delete (`destroy`, or removing the declaration) remove the repository and every image in it |

- **Adopt first:** an existing repository is adopted, and `apply` changes only
  the settings that differ. `cloudgear import --all` and
  `cloudgear import @aws.ECR registry.<name>` read it without changing anything;
  `import --arn` does not support ECR. Tags are applied only when cloudgear
  creates the repository.
- **Lifecycle policy:** a policy is cloudgear's if every rule's description
  starts with `cloudgear:`. cloudgear MUST NOT replace or delete any other
  policy. If the repository has a different one, `apply` stops before changing
  anything and tells you to set `keepUntaggedDays: false` or delete that policy.
- **Tag exclusions:** a repository set to `IMMUTABLE_WITH_EXCLUSION` or
  `MUTABLE_WITH_EXCLUSION` keeps that setting; `immutableTags` does not change
  or report it.
- **Destroy:** the repository is deleted only if the applied config had
  `allowDestroy: true`. `destroy`, and `apply` after you remove the
  declaration, check that before changing anything. Deleting a repository
  deletes its images. Import never records `allowDestroy`; the next `apply`
  does.
- **Cost:** ECR charges for stored image data, so the untagged-image expiry is
  on by default.

## Streams: `@cloudgear/stream`

`Stream` declares a data stream. Constructing it does nothing; `cloudgear apply`
creates it, or adopts the one that already has the name. AWS (Kinesis Data
Streams) is the first provider.

```ts
import { Stream } from "@cloudgear/stream";

new Stream("aws", "tranquilo-events", { shards: 2 });
```

The second argument is the stream name, used as is (1-128 letters, digits,
`.`, `_`, `-`).

| Option | When creating | Meaning |
| --- | --- | --- |
| `mode` | `"provisioned"` | `"provisioned"` (you pick the shards) or `"on-demand"` (AWS scales it) |
| `shards` | `1` | Provisioned mode only, 1-10000 |
| `retentionHours` | `24` | 24-8760; longer retention costs extra |
| `allowDestroy` | `false` | Lets a delete (`destroy`, or removing the declaration) remove the stream and its data |

- **Existing streams:** the defaults apply only when cloudgear creates the
  stream. On an existing stream, `apply` changes only the options you set, so
  declaring `new Stream("aws", "x")` never scales down or shortens a stream
  someone sized differently. Removing an option later leaves the stream as it
  is. Changes run one at a time, each after the stream is `ACTIVE` again; `apply`
  waits up to 5 minutes for that and otherwise stops so you can run it again.
- **Shards:** Kinesis can double or halve the shard count in one step, so
  `apply` rescales in steps (1 to 10 shards takes 1, 2, 4, 8, 10). AWS also
  limits how often a stream can be rescaled or switched between modes; its
  error is shown as is. `shards` on an on-demand stream is an error.
- **Retention:** shortening it makes older records unreadable for good, so it
  needs `allowDestroy: true` in the config.
- **Adopt first:** an existing stream is adopted instead of recreated.
  `cloudgear import --all` and `cloudgear import @aws.Kinesis stream.<name>` read it
  without changing anything; `import --arn` does not support Kinesis. Import
  never records `allowDestroy`; the next `apply` does. Tags are applied only
  when cloudgear creates the stream.
- **Destroy:** the stream is deleted only if the applied config had
  `allowDestroy: true`. `destroy`, and `apply` after you remove the
  declaration, check that before changing anything. Deleting a stream deletes
  its data.
- **Cost:** a stream bills every hour it exists, even when idle. As a rough
  guide, one provisioned shard is about $11 a month and an on-demand stream
  about $29 a month before any traffic; check current AWS pricing.
- **No client yet:** `Stream` only provisions the stream. Reading and writing
  records is not part of the package yet.

## Networks: `@cloudgear/network`

`Network` names an existing VPC. cloudgear never creates, changes or deletes
VPCs, subnets or security groups. Pass it to the router to run every function
inside that VPC, for example to reach a private database or cache:

```ts
import { Network } from "@cloudgear/network";

const network = new Network("aws");                        // the region's default VPC
// const network = new Network("aws", { vpc: "vpc-0abc1234", subnets: ["subnet-..."], securityGroups: ["sg-..."] });

new FunctionRouter("aws", { authenticated: "iam", network }).url("GET", "/items", "./api/items.ts");
```

| Option | Default | Meaning |
| --- | --- | --- |
| `vpc` | the default VPC | An existing VPC id |
| `subnets` | one subnet per availability zone | Subnet ids inside the VPC (at most 16) |
| `securityGroups` | the VPC's default security group | Security group ids in the VPC (at most 5) |

`subnets` and `securityGroups` need a `vpc`. Without a `network`, functions run
outside any VPC, as before.

- **No outbound internet.** A Lambda in a VPC cannot reach the internet, or AWS
  services without an endpoint, unless its subnets route through a NAT gateway
  or the VPC has endpoints. The default VPC has only public subnets, and a
  Lambda there still has no internet, even if a NAT gateway exists; you need
  private subnets routed to one, named with `subnets`. cloudgear MUST NOT
  create any of this. Check that every function on the router can live without
  outbound calls before you set `network`. A NAT gateway is per availability
  zone and costs roughly $33 a month each before traffic; check current AWS
  pricing.
- **Default security group.** The VPC's default security group lets its members
  reach each other, which is what a cache or database in the same group needs.
  If you changed it, name your own with `securityGroups`.
- **What `apply` does.** It looks the VPC, subnets and groups up first, so a
  wrong id fails before anything is created. It then sets the function's VPC
  configuration and attaches `AWSLambdaVPCAccessExecutionRole` to the
  function's role, which Lambda needs; that includes an imported role. Removing
  `network` clears the configuration and detaches that policy only from roles
  cloudgear created. A route's own `options` MUST NOT set `vpc`, `subnets` or
  `security_groups` when the router has a `network`.
- **Subnets.** Without `subnets`, cloudgear takes one subnet per ordinary
  availability zone, the one with the most free addresses, and logs which. In a
  VPC that mixes public and private subnets that choice is arbitrary, so name
  the subnets you want.
- **Later applies.** `apply` looks the network up again whenever a function's
  configuration changes, so a subnet or security group added since the last
  apply can change the function's VPC configuration without the plan showing
  it.
- **Permissions.** The deploying identity needs `ec2:DescribeVpcs`,
  `ec2:DescribeSubnets` and `ec2:DescribeSecurityGroups`, and
  `iam:AttachRolePolicy` and `iam:DetachRolePolicy` for the VPC access policy.
- **Limits.** The network is router-wide. `cloudgear import` records the VPC
  an imported function runs in; if the config has no `network`, `apply` takes it
  out of that VPC. After a function in a VPC is deleted,
  AWS can hold its network interfaces for a while, which delays deleting the
  subnets or groups it used.

## Caches: `@cloudgear/cache`

`Cache` declares a managed in-memory cache. Constructing it does nothing;
`cloudgear apply` creates it, or adopts the one that already has the name. AWS
(ElastiCache) is the first provider.

```ts
import { Cache } from "@cloudgear/cache";

const cache = new Cache("aws", "sessions");

export async function handler() {
  const [host, port] = [cache.host, cache.port];   // from CLOUDGEAR_CACHE_SESSIONS
  // connect with the Redis or Memcached client you use
}
```

| Option | Default | Meaning |
| --- | --- | --- |
| `engine` | `"valkey"` | `"valkey"` or `"redis"` (same protocol) or `"memcached"` |
| `size` | `"micro"` | One node: `"micro"`, `"small"` or `"medium"` (`cache.t4g.*`) |
| `network` | the default VPC | A `Network` from `@cloudgear/network` |
| `allowDestroy` | `false` | Lets a delete (`destroy`, or removing the declaration) remove the cache and its data |

Assign the cache to a variable: cloudgear finds the functions that use it by
following references to that variable.

- **Functions that use it.** Each function whose code reaches `cache` runs in
  the cache's network, with `CLOUDGEAR_CACHE_<NAME>` set to `host:port`, filled
  in once the cache exists. Other functions are not touched. If the router's
  `network` differs from the cache's, or one function uses caches in different
  networks, `generate` stops.
- **No outbound internet** for those functions; see Networks above. cloudgear
  does not create a NAT gateway.
- **Access.** The cache and the functions share the network's security groups
  (the VPC's default group unless you name some), which let their members reach
  each other. The cache has no password and no TLS, and encrypts data at rest.
  Anything else in those groups can reach it.
- **Creating takes minutes.** `apply` waits up to 20 minutes; if it gives up,
  run it again and it adopts the cache and keeps waiting. A single node has no
  replica, so a failure or maintenance loses its contents.
- **Adopt first.** An existing cache is adopted. A different node type, or
  valkey or redis against memcached, is an error, because AWS cannot change
  that in place; valkey and redis are not told apart. `cloudgear import --all`
  and `cloudgear import @aws.ElastiCache cache.<name>` read it without changing
  anything and never record `allowDestroy`. cloudgear does not check which
  network an adopted cache lives in, so give the cache the network it already
  uses. The network cannot change after the first apply.
- **Destroy.** The cache is deleted only if the applied config had
  `allowDestroy: true`, and `destroy` checks that before changing anything. It
  waits up to 20 minutes for the cache to go and then deletes the subnet group
  cloudgear made for it; if it gives up, run it again, because a second run
  waits for the delete already under way. If a cache is replaced, the functions
  that use it are updated with the new endpoint, even when the same apply also
  changes their code.
- **Cost.** A cache bills every hour it exists, even idle. As a rough guide the
  smallest node is about $9 to $12 a month; check current AWS pricing.
- **Permissions.** On top of the Networks list, the deploying identity needs the
  ElastiCache create, describe and delete actions for replication groups, cache
  clusters and subnet groups.

## Instances: `@cloudgear/instance`

`Instance` declares a virtual machine. Constructing it does nothing;
`cloudgear apply` starts it, or adopts the one that already has the name. AWS
(EC2) is the first provider.

```ts
import { Instance } from "@cloudgear/instance";

new Instance("aws", "worker", { size: "small", keyName: "ops", userData: "#!/bin/sh\nyum -y update\n" });
```

The instance is tagged `Name` with `<project>-<name>`, and that tag is how
cloudgear finds it again.

| Option | Default | Meaning |
| --- | --- | --- |
| `size` | `"micro"` | `"micro"`, `"small"` or `"medium"` (`t4g.*`, arm64) |
| `image` | latest Amazon Linux 2023 (arm64) | An AMI id; use an arm64 image |
| `diskGb` | the image's own size | Root volume size, 1-16384 GB; encrypted `gp3` |
| `keyName` | none | An existing key pair, to log in with SSH |
| `profile` | none | An existing instance profile name |
| `userData` | none | A script run at first boot, up to 16 KB |
| `network` | the default VPC | A `Network` from `@cloudgear/network` |
| `allowDestroy` | `false` | Lets a delete (`destroy`, or removing the declaration) terminate the instance |

- **Network.** The instance goes in a subnet of the network (the next one is
  tried if a zone does not offer the type) and uses the network's security
  groups (the VPC's default group unless you name some). Whether it gets a
  public address follows the subnet. cloudgear opens no ports; with the default
  group, only members of that group can reach it. Instance metadata requires
  IMDSv2. With `diskGb` set, the root volume is an encrypted `gp3`; without it
  the volume follows the image and your account's defaults.
- **Fixed at creation.** `size`, `image`, `diskGb`, `keyName`, `profile`,
  `userData` and the network apply only when the instance is created. Changing
  one stops `apply` with an error: use a new name to replace the instance.
- **`userData` is not secret.** It is written to the generated config and the
  state, and anyone who can describe the instance can read it. You MUST NOT put
  credentials in it, and MUST NOT build it from environment variables that hold
  secrets.
- **Adopt first.** `apply` takes over an instance with that name only if
  cloudgear started it, which makes a retry after a crash safe. An instance it
  did not start is an error, so a foreign instance with the same `Name` is never
  terminated by mistake; adopt it on purpose with `cloudgear import --all` or
  `cloudgear import @aws.EC2 instance.<name>`, which read it without changing
  anything, record its real network, and never record `allowDestroy`. A
  different size or image, or two instances with the name, is an error. A
  stopped or stopping instance is left alone. If a managed instance is
  terminated outside cloudgear, `apply` says so instead of starting a new one;
  remove its entry from `.cloudgear/state.json` to start again.
- **Starting.** `apply` waits up to 5 minutes for it to run; if it gives up, run
  it again and it adopts the instance.
- **Destroy.** The instance is terminated only if the applied config had
  `allowDestroy: true`, and `destroy` checks that before changing anything.
  Terminating deletes its root volume.
- **Cost.** An instance bills every hour it runs, plus its disk and, when its
  subnet gives it a public address, the public IPv4 address. As a rough guide a
  `t4g.micro` is about $6 a month plus about $3.60 for the address; check
  current AWS pricing.
- **Permissions.** On top of the Networks list, the deploying identity needs
  `ec2:RunInstances`, `ec2:DescribeInstances`, `ec2:TerminateInstances`,
  `ec2:CreateTags`, and `ssm:GetParameter` for the image lookup. `diskGb` also
  needs `ec2:DescribeImages`, and `kms:CreateGrant`,
  `kms:GenerateDataKeyWithoutPlaintext`, `kms:DescribeKey`, `kms:Decrypt` and
  `kms:ReEncrypt*` when the account's default EBS key is customer-managed.
  `profile` needs `iam:PassRole`.

## Mail: `@cloudgear/mail`

`Mailer` sends mail from the domain of a `DNS`. AWS (SES) is the first provider.
Constructing it does nothing. The client sends through the SES v2 API with the
function's credentials, so the domain MUST be a verified SES identity.

```ts
import { DNS } from "@cloudgear/dns";
import { Mailer } from "@cloudgear/mail";

const mail = new Mailer("aws", new DNS("aws", "example.com"), { from: "hello@example.com" });

export async function welcome({ email }: { email: string }) {
  const id = await mail.send({ to: email, subject: "Welcome", text: "Hello!", html: "<p>Hello!</p>", tags: { campaign: "welcome" } });
  return { id };
}
```

- `send` checks the message first: at least one recipient (50 at most across `to`, `cc`
  and `bcc`), valid addresses, a one-line subject, a `text` or `html` body, and a sender
  on the domain or one of its subdomains. It resolves to the provider's message id.
- The sender defaults to `noreply@<domain>`; the `from` option changes it, and a
  message can name another sender on the domain.
- Options: `region`, `configurationSet`, `mailFromSubdomain` and `dmarcPolicy`
  (`none`, `quarantine` or `reject`). The last two describe the records `apply` is
  meant to write; they are checked now and used when provisioning arrives.
- `CLOUDGEAR_MAIL_DRIVER=memory` records messages in memory for tests
  (`memoryMail()` and `resetMemoryMail()` from `@cloudgear/mail/drivers/memory`).
- The Go CLI provisions it: `cloudgear generate` (Go build) writes the SES identity for the domain and grants the
  functions that call `send` `ses:SendEmail`. Creating
  the identity needs an SES driver, which the Go CLI does not have yet; until then verify the domain in SES yourself
  (DKIM records in the zone, and production access, because a new SES account can only send to verified addresses).
- Go (`github.com/elaous/cloudgear/go/mail`) and Python (`cloudgear.Mailer`) clients send the same messages with the same checks.

## Tables: `@cloudgear/table`

`Table` is a key-value table with one partition key and an optional sort key. AWS
(DynamoDB, billed per request) is the first provider. Constructing it does nothing.
The client calls DynamoDB with the function's credentials against the table named in
`CLOUDGEAR_TABLE_<NAME>`.

```ts
import { Table } from "@cloudgear/table";

const orders = new Table("aws", "orders", { partitionKey: "customer", sortKey: "id" });

export async function place({ customer, id }: { customer: string; id: string }) {
  const created = await orders.put({ customer, id, placed: Date.now() }, { ifNotExists: true });
  const { items, next } = await orders.query({ partition: customer, sortBeginsWith: "2026-", limit: 20 });
  return { created, items, next };
}
```

- `get`, `put`, `delete` and `query` check keys first: a non-empty string by default,
  `number` or `binary` with `partitionKeyType` and `sortKeyType`. An item is at most 400 KiB.
- `put` with `ifNotExists` resolves `false` and writes nothing when the key is taken.
- `query` reads one partition in sort order (`descending` reverses it), optionally by
  `sortBeginsWith`; pass `next` as `startAfter` for the following page. Reads are consistent.
- Options: `ttlAttribute`, `region` and `allowDestroy`.
- `CLOUDGEAR_TABLE_DRIVER=memory` keeps items in memory for tests (`resetMemoryTables()` from
  `@cloudgear/table/drivers/memory`).
- The Go CLI provisions it: `cloudgear generate` (Go build) writes a DynamoDB table named
  `<project>-<name>`, sets `CLOUDGEAR_TABLE_<NAME>` in the functions that use it and grants them
  `dynamodb:GetItem`, `PutItem`, `DeleteItem` and `Query` on it. Creating the table needs a DynamoDB driver, which the Go CLI does not have yet.
  `@cloudgear/table` for Go (`github.com/elaous/cloudgear/go/table`) has the same methods; the Python client is in `python/`.

## Policies: `@cloudgear/iam`

`cloudgear` writes one inline policy on each function's role, from the permissions
it infers (blob stores, secrets, event buses). Anything else the function may do is
declared with a `Policy`, from a JSON file or an object literal:

```ts
import { FunctionRouter } from "@cloudgear/functions";
import { Policy } from "@cloudgear/iam";
import readBucket from "./policies/read-bucket.json";   // an exported policy, see `cloudgear import --write-policies`

const reader = new Policy("aws", { name: "read-bucket", document: readBucket });
const queue = new Policy("aws", {
  name: "send-queue",
  document: { Version: "2012-10-17", Statement: [{ Effect: "Allow", Action: "sqs:SendMessage", Resource: "arn:aws:sqs:us-east-1:111122223333:jobs" }] },
});

new FunctionRouter("aws", { policies: queue }).url("GET", "/items", items, { policies: [reader] });
```

- `policies` takes one `Policy` or an array, on a route or on the router (for every
  function). A `Policy` MUST be assigned to a variable. Its `name` and `document`
  MUST be literals: an object literal, or the default import of a relative `.json`
  file. `generate` reads the file; nothing is run. Names are 1 to 128 of
  `A-Za-z0-9_+=,.@-`, unique, and MUST NOT start with `cloudgear`; a document needs
  `Version`, and `Statement` entries with `Effect`, an action and a resource, in at
  most 10,240 characters.
- On AWS each is put on the function's role as an inline policy under its own name,
  next to the one cloudgear infers, so the function gets the union. A changed
  document is a `permissions` update in `plan`; a policy taken out of the code is
  removed from the role; `destroy` removes them, even from a role cloudgear leaves in
  place (an imported function's). A function's role has to stay within IAM's 10,240
  characters of inline policy in all.
- `generate` warns about an `Allow` statement with `"Action": "*"` or
  `"Resource": "*"`: that is the line to read twice in a review.
- Rules checked before `apply`: `Version` is `"2012-10-17"` (the old version
  turns policy variables off), no `Principal`, a unique string `Sid`, a non-empty
  `Action` and `Resource`, and a `Condition` that is an object. The declared
  policies and the inferred one together MUST stay under IAM's 10,240 characters
  for the role; `apply` refuses before it puts any of them when they do not. On
  an imported role that is shared by several functions, a policy name that more
  than one of them declares stays on the role until the last of them drops it,
  and the role may carry other policies that count towards that limit.
- Only inline policies, for now: a customer-managed policy is not a `Policy`.
  Naming a policy after one the role already has (for example after
  `cloudgear import --write-policies`) makes cloudgear take that policy over: the next `apply`
  overwrites it with the document in your repository.

## `cloudgear import`

`cloudgear import` adopts things that already exist in the cloud into state, so
`apply` does not try to create them again:

```sh
cloudgear import web.example.com                   # a bucket from the config's resources
cloudgear import api-items                         # a function, by name
cloudgear import @aws.Certificate www.example.com  # when several things share a name
cloudgear import --all                             # everything planned that already exists
```

- The ARN says what kind of thing it is, so the type is not needed:
  `cloudgear import --arn arn:aws:acm:...` finds the certificate it describes and
  adopts the config entry for its domain (a distribution, by the domains it
  answers to; a function or rule, by name; a bucket, by its physical name, else its
  config name). With a name, the
  ARN picks the right one of several that share it: `cloudgear import
  www.example.com --arn arn:aws:acm:...` is the certificate, not the
  distribution. A type that disagrees with the ARN is an error. If no entry fits,
  each reason is listed and nothing is recorded; when the ARN fits several
  entries (a distribution with two aliases that both have a CDN entry), none is
  recorded and you are asked to say which. An object ARN is not a bucket ARN. A
  bucket is recorded without a lookup in the cloud, as before.
- `--arn <arn>` says exactly which one to adopt when the name is not enough, for
  example two certificates for a domain: `cloudgear import @aws.Certificate
  www.example.com --arn arn:aws:acm:us-east-1:...:certificate/...`. Accepted
  ARNs (any partition: `aws`, `aws-cn`, `aws-us-gov`): an ACM certificate (its domain must be the config's, it must be in the
  certificate's region, and issued or waiting for validation), a CloudFront
  distribution (it must answer to the config's domain), a Lambda function (the
  function's own ARN, not a version or alias, in the functions' region) and an
  EventBridge rule on the default bus (their names must be the ones the config
  deploys), and an S3
  bucket (`arn:aws:s3:::name`, also as the second argument:
  `cloudgear import web.example.com arn:aws:s3:::web.example.com`). Without
  `--all`, one thing at a time.
- A bucket is only recorded (optionally under another physical name:
  `cloudgear import myblob my-existing-bucket`). Imported buckets are never
  created, changed or deleted (`destroy` only forgets them), and functions that
  use them get that physical name in their env and IAM policy. A name that is
  also a bucket's takes the bucket; use `<type> <name>` for the others.
- Functions (found by their name), ACM certificates (by domain, in the
  certificate's region; an issued one wins over a pending one), CloudFront
  distributions (by alias hostname) and schedule rules (by name) are looked up
  in AWS and their ARNs, role, URL and ids recorded. They are managed from then
  on: the next `cloudgear plan` shows them as updates (except an issued
  certificate, or a distribution that serves a bucket, that already matches the config,
  which have nothing to update), and
  `apply` brings them in line with the config without creating them again. `destroy` deletes them,
  except a function's IAM role when cloudgear did not create it (an imported
  function may use a shared one); the inline policy cloudgear adds to that
  role is removed.
- `import` compares an imported bucket distribution with what `apply` would build
  (aliases, certificate, origins, behaviors and their policies, root object, price
  class, web ACL, logging, custom errors, geo restriction, IPv6; not the comment or
  the HTTP version). If they match, it is recorded as up to date and `plan` shows no
  change; the access control the console made for the bucket origin is reused instead
  of a new one, and `destroy` leaves it in place. Otherwise it plans as an update, which
  `apply` runs in place. It is matched only when its certificate is already in state
  (import `--all`, or the certificate first), the bucket origin uses an access control,
  and it has no other origins; the router's distribution is always an update. A match
  does not check the DNS record or the bucket policy; the next change does.
- Every other origin of an imported distribution (all but the bucket's own and
  cloudgear's, with the path behaviors that reach them, if any) is kept without anything in the TypeScript setup.
  `import` writes them into `cloudgear.prototxt` as `attached` blocks of that
  CDN (CloudFront's own JSON for each origin and for the path behaviors that
  reach it), and `generate` carries them over when it rewrites the file. They are
  added to the distribution after cloudgear's own origins and path behaviors, so
  their path patterns MUST differ from cloudgear's, and their ids MUST NOT start
  with `cloudgear-site` or `cloudgear-fn-`. Delete an `attached` block to drop
  that origin. A distribution that was imported before this existed is not read
  again; remove it from `.cloudgear/state.json` and import it again to pick them
  up. The default behavior itself is still rebuilt, so an origin only it used is
  kept but unused. Behaviors that send requests to functions redirect `http` to
  `https` when they only read (GET, HEAD), and refuse `http` when they accept writes.
- An existing distribution's web ACL (the `CreatedByCloudFront-...` one the console
  adds, or your own) is kept with `webAcl: true` on the CDN, for
  example `new CDN("aws", cert, { bucket, webAcl: true })`; the CDN that serves
  the router takes it too (`options: { web_acl: true }` means the same). `apply` then leaves
  whatever ACL the distribution has (a WAFv2 ACL or a WAF Classic one) in place,
  and `import` says which one it keeps. To name one instead, give its WAFv2 web ACL
  ARN in `us-east-1` (the `aws` partition only): `webAcl: "arn:aws:wafv2:..."`;
  that ACL is attached on create as well as on update. Without the option `apply`
  detaches the ACL, and removing the option detaches it too. `true` on a new
  distribution attaches nothing. cloudgear does not create or change web ACLs; the
  ACL MUST be in the account the distribution is in, and associating it may need
  `wafv2:GetWebACL` and `wafv2:AssociateWebACL` (and `wafv2:DisassociateWebACL` to
  detach) next to the CloudFront permissions; an ACL the credentials cannot use
  fails `apply` with AWS's error.
- `cloudgear dump-distributions [domain...]` writes each distribution's live CloudFront
  config as JSON, found by alias (default: the CDNs in the config; `--all`: every
  distribution that has an alias, once each), to `.cloudgear/distributions/<domain>.json`.
  It only reads, and needs `cloudfront:ListDistributions`, `cloudfront:GetDistribution`
  and `cloudfront:GetDistributionConfig`. A named domain with no distribution is a warning
  and a non-zero exit. The values of custom origin headers are replaced by `<redacted>`;
  the rest is as CloudFront returns it (ARNs, account ids, the free-text comment), so
  check it before sharing. `.cloudgear/` SHOULD be git-ignored, and so MUST any other
  `--dir`.
- **Read the warnings.** `apply` rebuilds an imported distribution's config from
  yours, so `import` lists what it would drop: a web ACL, access logging,
  custom error responses, a geo restriction, path behaviors and origins that are
  not in the config, a non-default price class, a default root object other than `index.html` (a CDN that serves a bucket; keep an empty one with `options: { default_root_object: "" }`). An imported function's code is
  replaced by the bundle, its handler becomes `index.handler`, and its
  environment variables that are not in the config are removed. `import` only
  warns; look at `cloudgear plan` and your console before `apply`. A Route 53
  alias record for the hostname is not seen by the DNS check (only CNAMEs are).
  Tags are not added to imported things until they are recreated, and a
  container-image function cannot be imported.
- An imported certificate that is already issued needs nothing: `apply` reads its
  status and leaves it alone, without touching DNS. One still waiting for
  validation is validated as before (the CNAME is written and polled).
- The certificate search covers every key type and takes the issued one that
  expires last; an IMPORTED certificate is used as it is, without waiting for DNS
  validation. Reserved concurrency and the URL's auth type are read from the
  function, so the plan changes only what differs.
- Functions imported with a role of their own keep a policy named
  `cloudgear-<function>` on it, so several functions on one role do not
  overwrite each other, and `destroy` removes only that policy and not the role.
- `import --all` records everything it finds even when one lookup fails, then
  lists the failures and exits 1. `destroy` before the first `apply` deletes an
  imported distribution without removing its DNS record or bucket-policy
  statement, which `apply` records; run `apply` first.
- With `--write-policies <dir>` an imported bucket's policy goes to
  `<dir>/buckets/<bucket>/policy.json` (a bucket without one is noted; a policy the
  credentials cannot read is a warning, not a failure; it needs `s3:GetBucketPolicy`).
  cloudgear adds only its own statement for a CDN to that policy; the rest is left as it is.
- `--write-policies <dir>` also writes the IAM policies of an imported function's
  role as JSON files, so what the function may do is in the repository and in
  review: `<dir>/<role>/inline-<policy>.json` for each inline policy,
  `<dir>/<role>/managed-<policy>.json` for each customer-managed policy attached,
  and `<dir>/<role>/index.json` listing both and the AWS-managed policies
  attached by ARN. The policies cloudgear itself writes (`cloudgear`,
  `cloudgear-<function>`, on the role cloudgear made) are skipped. A role's
  permissions boundary and trust policy are not exported, so the files can
  show more than the function may do. Export can be run again for a function
  that is already imported; files are checked together before any is written,
  and each says whether it was written, overwritten or unchanged (the directory
  is not cleaned of policies since removed from the role). If IAM refuses a read,
  the function is still imported and a warning says why. It only reads: cloudgear does not manage
  these policies, and the function keeps them. It needs `iam:ListRolePolicies`,
  `iam:GetRolePolicy`, `iam:ListAttachedRolePolicies`, `iam:GetPolicy` and
  `iam:GetPolicyVersion`. Files are written only under `<dir>`, and policies can
  name resources and accounts, so review them before committing.
- With `--all`, whatever is not found is left for `apply` to create. A thing
  that has no import yet (API Gateway domains, event buses and rules) is skipped.
- Import changes only the state file. It needs read access to the service it
  looks in (`lambda:GetFunction`, `acm:ListCertificates`,
  `cloudfront:ListDistributions`, `events:DescribeRule`, `s3:ListBucket`), and
  your credentials, like `apply`.
- A function that had its own role keeps it, and `apply` adds the inline policy
  cloudgear manages to that role; check the role's other policies first.

## Packages

The workspace packages under `ts/packages/` are imported by apps and bundled into
deployed functions. They are not on npm; install from GitHub Releases.

| Package | Purpose |
| --- | --- |
| `@cloudgear/functions` | `FunctionRouter`, `jwtAuth`, `cron`, `schedule`, `response`, the Lambda and Cloud Functions adapters |
| `@cloudgear/blob` | `BlobStore`, `policy`, `permissions`, `grant` |
| `@cloudgear/cdn` | `Cert` and `CDN` |
| `@cloudgear/dns` | `DNS` and its Gandi and Route 53 drivers |
| `@cloudgear/events` | `EventBus` and `on` |
| `@cloudgear/mail` | `Mailer` (SES) |
| `@cloudgear/database` | `Database` (Neon) |
| `@cloudgear/registry` | `Registry` (ECR) |
| `@cloudgear/stream` | `Stream` (Kinesis) |
| `@cloudgear/network` | `Network` (existing VPC) |
| `@cloudgear/cache` | `Cache` (ElastiCache) |
| `@cloudgear/instance` | `Instance` (EC2) |
| `@cloudgear/secrets` | `SecretStore` |
| `@cloudgear/core` | One import for the decorators and helpers, plus `guard` |
| `@cloudgear/debug` | `CG_DEBUG` logging |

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
| DNS drivers (Route 53, Gandi) | `cli/internal/drivers/dns` | `cli/internal/drivers/aws` |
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
| GCP drivers (GCS, Cloud Functions, Certificate Manager, Cloud CDN) and bucket grants | `cli/internal/drivers/gcp` | `apply.Register("gcp", ...)` |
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

## Status

Early draft. `aws` has the deploy drivers; `gcp` deploys buckets and functions so far (see Google Cloud and Hybrid clouds);
`BlobStore` is the only storage client. Function URLs are IAM-protected, so
the router needs AWS credentials (see Authentication). Input objects are not
validated against their TypeScript types at runtime. An app has any number of
CDNs for static sites but at most one that serves the router. Static sites upload to
AWS and GCS buckets; a `CDN` serves an AWS bucket through CloudFront or a public GCS bucket through Cloud CDN.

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

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Participation is covered by the
[Code of Conduct](CODE_OF_CONDUCT.md). Report vulnerabilities as described in
[SECURITY.md](SECURITY.md).

## Licence

[MIT](LICENSE).
