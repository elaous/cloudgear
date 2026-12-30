# Functions and the router

How an app declares its HTTP API with `FunctionRouter`, how requests reach the functions, and how callers and end users are authenticated.

## Routes and handlers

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

### Request, response and files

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

## JavaScript modules

`generate` follows a relative import that names an `.mjs` file in full. In a
module whose imports cannot reach `@cloudgear/*`, a member of an untyped value
grants what every declaration of that name uses, so a function MAY get more
access than it needs. A method an installed package declares counts the same way.
CommonJS files and extensionless imports of `.js` files are not followed.

## Runtime: `FunctionRouter`

`new FunctionRouter(provider, options)` takes `authenticated: "iam" | "none"`
(default `"iam"` for `aws`; see [Authentication](#authentication)), plus `credentials`, `region`,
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

### `router.url(name).invoke(input, options?)`

`url(name)`, with a single argument, registers nothing. Its `invoke` calls the route's function with `input` as a
server-side call: no HTTP route, `rateLimit` or `authenticate` hook runs first, so code that reaches it MUST decide who
may call. It returns the function's `Response`, and needs no `listen()`.

```ts
export async function profile(id: string) {
  const res = await router.url("me").invoke({ id });
  return res.json();
}
```

`invoke` MUST NOT run at the top level of a module that holds deployed handlers: the module's top level also runs when
a function starts, and the call would throw `CG-007` there.

`input` is a JSON object (default `{}`); path params are ordinary fields of it. `options` takes `context` (a deployed
function trusts it only on `aws` with `authenticated: "iam"`, when no `cert` or CDN serves the router and the route is
not `authenticated: "none"`), `headers` (for a deployed function, such as a `jwtAuth` token header other than
`authorization`) and `signal` (replaces the router's timeout in remote mode; in local mode an aborted signal stops
the call before it starts, not while the function runs). In remote mode the caller needs the same IAM permission
as the router (see [Authentication](#authentication)).

| Mode | What happens |
| --- | --- |
| local | the function runs in this process, on JSON copies of `input` and `context`; a throw answers `500` |
| remote | the invoke envelope is sent to the route's function URL, even when a domain serves the router, SigV4-signed when the router is `"iam"` |

Errors are thrown with a code:

| Code | Cause |
| --- | --- |
| `CG-004` | no route has that name |
| `CG-005` | `input` is not a JSON object, or `input` or `context` is not JSON |
| `CG-006` | the route has `request: true`; call it with `router.fetch(path, init)` |
| `CG-007` | inside a Lambda function, with no endpoints and no `mode: "local"` (GCP has no such check) |
| `CG-008` | the route's script did not load |
| `CG-009` | remote mode with no endpoint for the route |
| `CG-010` | the request to the function failed or was aborted; `cause` holds the error |
| `CG-011` | `headers` sets `content-type`, `host`, `x-cloudgear-route`, `x-amz-*`, or `authorization` on a signed call |

`cloudgear generate` does not yet accept a deployed function that uses the router, so `invoke` is for the code that
hosts the router.

### Authentication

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

### End-user authentication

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
`header`, see [Identity on the API domain](domains-and-cdn.md#identity-on-the-api-domain)) against the issuer's JWKS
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
