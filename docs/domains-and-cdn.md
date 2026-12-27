# Domains, certificates and CDNs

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

## Serving the router through a CDN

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
access control of type Lambda, and allows only that distribution to call each
function. Caching is off.
A request that matches no route reaches the function whose name sorts first, which answers 404.
A site `CDN` and a router `CDN` MAY coexist,
each with its own `Cert`.

Provider `gcp` has no `cert` form: a router MAY be served by Google Cloud API Gateway
through an `api { provider: "gcp" }` block, at the gateway's own `gateway.dev` hostname
and without a custom domain or a router CDN; see [clouds.md](clouds.md#google-cloud).

| | API Gateway (`cert`) | CDN (`router`) |
| --- | --- | --- |
| Price | about $1 per million requests | within CloudFront's request pricing and free tier |
| Same path, different methods, different functions (`"*"` counts as a method of its own) | supported | supported (a CloudFront Function picks the function) |
| `"*"` route | `ANY /path` | behavior allows `GET`, `HEAD`, `OPTIONS`, `PUT`, `POST`, `PATCH` and `DELETE` |
| Routes | up to 300 | one origin per function, 25 by default (a quota) |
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

CloudFront routes by path only, so a CDN that serves a router publishes one CloudFront
Function that picks the function by method and path on every request (a `HEAD` request goes to
the `GET` route unless the path has a `HEAD` or a `"*"` route, and a `"*"` route yields to a
specific method on the same path) and answers 404 for anything else. Functions that share a path
for different methods, or a literal path such as `POST /items/new` that hides methods of the
param path covering it (`GET /items/{id}`), work without further options.

The distribution has no path behaviors besides the default one, which also keeps it to the 5
cache behaviors CloudFront's Free plan allows. CloudFront charges for the function's invocations
(about $0.10 per million after 2 million free a month; check current pricing), every request
pays a little latency, and the distribution has one origin per function (25 by default, a
quota). When every route only reads (`GET`, `HEAD`, `OPTIONS`), the default behavior allows only
those methods and redirects `http` to `https`; with any write route it allows all methods and
refuses `http`.

DNS providers (`new DNS(provider, domain, { zone })`): `"gandi"` (LiveDNS; set
`GANDI_TOKEN` to a personal access token, or the legacy `GANDI_API_KEY`),
`"vercel"` (Vercel DNS; see below) and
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

The `"vercel"` provider uses the Vercel REST API (`api.vercel.com`; records at
`/v5/domains/{zone}/records`, `/v2/domains/{zone}/records` and `/v1/domains/records/{id}`). It
reads `VERCEL_TOKEN`, and `VERCEL_TEAM_ID` (else `VERCEL_TEAM_SLUG`) to act for a team. The
zone MUST be a domain on the Vercel account or team. Vercel keeps one record per value and
addresses it by id, so `upsert` lists the zone (100 per page, following the `until` cursor),
keeps records whose name and type already hold a wanted value (patching a differing TTL),
reuses leftover records for new values, creates the rest, and deletes records no longer
wanted, in that order. `get` returns every value of the name and type; `remove` deletes all
of them and ignores a record that is already gone. The apex is the empty name. `TXT` values
are sent without quotes (quotes and `\"` escapes in the input are stripped), `CNAME` values
with a trailing dot, and CNAME and address values are compared ignoring case and the
trailing dot. TTLs are clamped to 60..2147483647 (default 300). Only `A`, `AAAA`, `CNAME`
and `TXT` are written, the types the `DnsDriver` handles. The driver does not retry, like
the Gandi driver: a 429 or 5xx fails the call. Responses are read up to 4 MiB, redirects
are not followed and each call times out after 30 seconds.

The list cursor `pagination.next` is a record creation timestamp sent back as `until`. The
docs do not say whether `until` is exclusive, so records that share a timestamp across a page
boundary MAY be skipped, which would make `get` miss a value or `upsert` create a duplicate.
This has not been observed against a live account. A `TXT` value of several quoted segments
(`"a" "b"`) is refused, because the docs do not say how Vercel joins segments; pass one string.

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
  (see [Identity on the API domain](#identity-on-the-api-domain)).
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

## Identity on the API domain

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
[`BlobStoreWebSite`](storage.md#static-websites-blobstorewebsite) uploads a site's files on `apply`; `invalidate` clears a CDN's cache afterwards.

Things that have not been checked against real services: all of the
CloudFront, ACM, API Gateway, Route 53, Gandi and Vercel calls are tested against
fakes only. The Gandi driver's URLs, authentication, field names, status codes
and TTL bounds were checked against Gandi's published LiveDNS reference
(api.gandi.net/docs/livedns), but never against a live account. The same holds for
the Vercel driver and the REST reference at vercel.com/docs/rest-api/dns; in
particular the `until` pagination cursor and the value formats described
above are as documented, not observed. The S3 origin
uses the regional bucket domain of the bucket's own `region` (see [Regions](cli.md#regions)).

### Response headers

A distribution sends no security headers of its own. The `response_headers_policy` option names a
CloudFront response headers policy, and `apply` sets it on every behavior the CDN declares:

```ts
// The AWS managed SecurityHeadersPolicy: HSTS, nosniff, X-Frame-Options and Referrer-Policy.
new CDN("aws", cert, { bucket, options: { response_headers_policy: "67f7725c-6f97-4210-82d7-5512b31e9d03" } });
```

- The managed policy has no `Content-Security-Policy`. For one, create a custom policy in CloudFront and give its id; cloudgear does not create policies.
- `apply` replaces the policy of an imported distribution, and `import` says which one goes.
- An `attached` behavior keeps its own `ResponseHeadersPolicyId`.

### Choosing how the CDN routes

`resolver` on a router CDN chooses how CloudFront picks the function:

| `resolver` | Edge matching | Use when |
| --- | --- | --- |
| `"pnm"` (default) | a CloudFront Function matches path and method | functions share a path, or there are more paths than the behavior quota allows |
| `"path"` | one CloudFront behavior per path pattern | no two functions share a path, there are few paths, and the per-request function charge is not wanted |

`"path"` fails at `generate` when two functions share a path or a literal path hides a param path's
methods, and warns when behaviors or origins pass CloudFront's default quota of 25.

A router CDN that was deployed with path behaviors and sets no `resolver` moves to `"pnm"` on its
next `apply`: the behaviors are replaced by one CloudFront Function, which adds a per-request
charge. Set `resolver: "path"` to keep the behaviors. A config generated by an older CLI keeps its
behaviors until it is regenerated.

`cdn.resolver.urlFor({ path, query })` builds the path and query string that `cdn.fetch` takes, and
`cdn.resolver.name` tells which resolver the CDN uses:

```ts
const response = await $api.fetch($api.resolver.urlFor({ path: "/api/boards", query: { limit: 10 } }), { method: "GET" });
```

### Calling a router CDN

`cdn.fetch(path, init)` on a CDN that serves a router adds `x-amz-content-sha256` to writes and
reads the CDN's URL from `.cloudgear/endpoints.json`, so it runs in Node only. A browser uses the
client in `@cloudgear/cdn/client`, which has no Node imports:

```ts
import { cdnClient } from "@cloudgear/cdn/client";

const api = cdnClient(); // the page's own origin; pass { base } to call another host
await api.fetch("/api/subscribe", { method: "POST", body: JSON.stringify({ email }) });
```

It hashes string, bytes, `Blob` and `URLSearchParams` bodies with Web Crypto, and refuses
`FormData` and any host in the path. `endpoints.json` stays in `.cloudgear/`, which apps keep out of
git because it holds deployed domains; a bundled client needs no file because it calls its own origin.

### Webhooks behind a CDN

CloudFront origin access control needs `x-amz-content-sha256` on every POST, PUT and PATCH. A
third-party sender (a payment or mail provider) cannot add it. A route with
`{ authenticated: "none" }` gets its own function whose URL takes unsigned calls, and the CDN
reaches that function without origin access control:

```ts
router.url("POST", "/api/webhooks/resend", "./api/webhooks/resend.ts", { authenticated: "none" });
```

- The route's function MUST verify the sender's signature, because anyone with the function URL can
  call it. `generate` warns about each such route.
- Routes that share a handler file share one function, so every route of that function MUST give
  the same `authenticated` value. Put webhooks in their own handler file.
- The option needs provider `aws` and a CDN on the router, and is accepted only as the literal
  `"none"`. On a router with `jwtAuth` an open function skips token verification. The TypeScript
  setup file declares the option; the Go and Python handler packages do not yet.
- The router keeps `authenticated: "iam"`. Only the open functions skip origin access control, and
  the planner records them in the CDN's `open_functions`, so changing the option updates the
  distribution.
