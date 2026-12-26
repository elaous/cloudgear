# cloudgear Go libraries

`github.com/elaous/cloudgear/go/<package>`, one module for the runtime libraries of the Go ecosystem.

Install with `go get github.com/elaous/cloudgear/go@vX.Y.Z`; see [docs/install.md](../docs/install.md) for tags and private-repository settings.

## table

A key-value table with a partition key and an optional sort key. On aws it is a DynamoDB table named by
`CLOUDGEAR_TABLE_<NAME>`; it behaves like the TypeScript `@cloudgear/table`.

```go
orders, err := table.New("aws", "orders", table.Schema{PartitionKey: "customer", SortKey: "id"})
created, err := orders.Put(ctx, table.Item{"customer": "ann", "id": "1"}, true) // false when the key is taken
page, err := orders.Query(ctx, table.QueryInput{Partition: "ann", SortBeginsWith: "2026-", Limit: 20})
next, err := orders.Query(ctx, table.QueryInput{Partition: "ann", Limit: 20, StartAfter: page.Next})
```

- Keys are non-empty strings unless `PartitionKeyType` or `SortKeyType` is `table.Number` or `table.Binary`.
- A full page has a `Next` cursor even when nothing follows, as DynamoDB reports it.
- `CLOUDGEAR_TABLE_DRIVER=memory` keeps items in memory for tests (`table.ResetMemory()` empties them).
- `table.WithDriver`, `table.WithRegion` and `table.Register` change the provider's client.

## mail

Sends email from a domain cloudgear verified, through SES on aws; it behaves like the TypeScript `@cloudgear/mail`.

```go
mailer, err := mail.New("aws", "example.com", mail.WithFrom("team@example.com"))
id, err := mailer.Send(ctx, mail.Message{To: []string{"ann@example.org"}, Subject: "Hello", Text: "Hi Ann"})
```

- The sender is `CLOUDGEAR_MAILER_<DOMAIN>`, else `WithFrom`, else `noreply@<domain>`; it MUST be on the domain.
- `CLOUDGEAR_MAIL_DRIVER=memory` keeps messages in memory for tests (`mail.MemorySent()`, `mail.ResetMemory()`).
- `mail.WithDriver`, `mail.WithRegion` and `mail.Register` change the provider's client.

## events

Publishes events to a bus, through EventBridge on aws; it behaves like the TypeScript `@cloudgear/events`.

```go
bus, err := events.New("aws", events.WithName("orders"))
id, err := bus.Publish(ctx, "order.created", map[string]any{"id": "1"}, events.WithSource("shop"))
```

- The bus name is in `CLOUDGEAR_EVENTBUS_<NAME>`; without `WithName` the bus is the account default bus.
- `CLOUDGEAR_EVENTS_DRIVER=memory` keeps events in memory for tests (`events.MemoryPublished()`, `events.ResetMemory()`).

## cache

Locates a cache that cloudgear created. It has no client of its own: connect with the Redis or memcached client you use.

```go
sessions, err := cache.New("aws", "sessions")
host, err := sessions.Host()
port, err := sessions.Port()
```

The address is `host:port` in `CLOUDGEAR_CACHE_<NAME>`.

## secrets

Reads secrets from SSM Parameter Store (default) or Secrets Manager; it behaves like the TypeScript `@cloudgear/secrets` `SecretStore`.

```go
store, err := secrets.New("aws", secrets.WithService(secrets.SecretsManager))
path, err := store.Path("/app/prod")
key, err := path.Get(ctx, "API_KEY")
```

- `Get` reads an environment variable of the secret's name first, then the store; a missing secret is an error naming the full path.
- `CLOUDGEAR_SECRETS_DRIVER=memory` keeps secrets in memory for tests (`secrets.NewMemoryDriver()`, `secrets.ResetMemory()`).
- `secrets.Register` sets the driver of a provider and service. Package `driversuite` tests a blob, secrets, table or DNS driver; see [Drivers](https://github.com/elaous/cloudgear/blob/main/docs/drivers.md).
- Loading declared bindings into the environment at start-up belongs to the functions runtime and is not part of this package.
- `Path.Env(names)` declares environment bindings; `secrets.Loader(bindings, nil)` fills the environment once without overwriting, and a hydrated variable serves only its own stored path.

## blob

Reads and writes objects in a bucket, or a path in one: S3 on aws, and Google Cloud Storage on gcp with `import _ "github.com/elaous/cloudgear/go/blob/gcs"`. It behaves like the TypeScript `@cloudgear/blob` `BlobStore`.

```go
uploads, err := blob.New("aws", "s3://my-bucket", blob.WithPath("uploads"))
err = uploads.PutJSON(ctx, "a.json", map[string]any{"id": 1}, "")
var out map[string]any
found, err := uploads.GetJSON(ctx, "a.json", &out)
keys, err := uploads.List(ctx, "")
```

- The bucket name is in `CLOUDGEAR_BLOB_<NAME>`; keys are relative to the store's path.
- `CLOUDGEAR_BLOB_DRIVER=memory` keeps objects in memory for tests (`blob.ResetMemory()`).
- `ProviderClient` returns the provider's own client (an `*s3.Client`); calls through it are not analyzed.

## functions

Declares HTTP routes and serves them in process; it behaves like the local mode of the TypeScript `@cloudgear/functions` `FunctionRouter`.

```go
router, err := functions.New("aws")
err = router.URL("POST", "/items/{id}", func(ctx context.Context, req *functions.Request) (any, error) {
	return functions.Respond(map[string]any{"id": req.Params["id"]}, functions.WithStatus(201)), nil
})
http.ListenAndServe(":3000", router)
```

- `Request.Input` merges body fields, query parameters and path parameters; later ones win.
- A handler returns a value (JSON, 200), `Respond(...)`, or `Fail(status, message)`; any other error answers 500 without detail.
- On the router, `LambdaHandler` and `GcpHandler`, an unmatched path answers 404; a matched path with no accepting method answers 405 with an `Allow` header; HEAD falls back to a GET route without a body; a `*` route yields to a specific-method route on the same path.
- `WithAuthenticator` runs before every route not marked `Public()`: no principal answers 401, an error answers 503.
- `JWTAuth(JWTOptions{Issuer: ..., Audience: ...})` verifies bearer tokens against the issuer's JWKS with asymmetric algorithms only and requires `sub`; a bad token is a 401, an unreachable JWKS a 503.
- `WithRateLimit(RateLimit{Limit: 100, Window: time.Minute, TrustProxy: true})` answers 429 with `retry-after`; counters are per process and bounded to 10,000 clients. `TrustProxy` keys on the first (leftmost) `X-Forwarded-For` entry, so use it only behind a proxy that overwrites the header; behind appending proxies (ALB, API Gateway) set `TrustedHops: n` to key on the nth entry from the right (1 is the last; a header with fewer entries, or an empty entry, gives the host of `r.RemoteAddr` (port, brackets and zone ID dropped, IPv4-mapped form unmapped, IPv6 compressed), else the shared key "unknown"; behind a proxy or load balancer where every client arrives from the proxy's socket address that fallback puts all those clients in ONE bucket, so the limit is shared, and `TrustProxy`/`TrustedHops` need a correctly configured `X-Forwarded-For`), which implies `TrustProxy`. `TrustedHops` is a `*int` so that 0 is rejected.
- The router answers 413 before authentication and routing for a request body over `MaxBodyBytes` (6 MB; a chunked body is read up to the limit before rate limiting, routing and authentication, so it answers 413 at the same point as one with a `Content-Length`); `Listen` allows 10 s for request headers, 5 minutes to read a whole request (enough for a 6 MB body at about 20 KB/s) and 120 s idle, and remote calls, fetches and CDN bucket fetches use clients that do not follow redirects and time out after 60 s of connecting and waiting for response headers, which does not bound reading the body (`WithTimeout` changes it and must be positive; it is ignored with `WithHTTPClient`; `FetchOptions.Timeout` overrides it for one `Fetch`, including `CDN.Fetch`; a context deadline or cancellation always applies as well). The Gandi driver times out after 30 s. In Python the timeout bounds each socket operation, not the whole body read.
- A `JWTAuth` token without `kid` is accepted when the JWKS has exactly one key; a failed verification refreshes the keys only for an unknown `kid`, at most once per 30 seconds. `Store.Close` on a blob store releases the client it opened.
- `LoadEndpoints(provider, file)` reads `CLOUDGEAR_ENDPOINTS`, `CLOUDGEAR_ENDPOINTS_FILE` or the nearest `.cloudgear/endpoints.json`, stopping at the project root.
- `lambda.Start(router.LambdaHandler())` (from `aws-lambda-go`) serves function URL events through the router's routes, including the router-to-function invoke protocol (`InvokeContentType`); `TrustContext()` accepts the principal and original request such a call carries and is safe only behind IAM. HEAD falls back to a GET route without a body.
- The authenticator runs before request parsing and the 404, so an unauthenticated caller gets 401 for every path except `Public()` routes. The router's rate limit does not apply behind `LambdaHandler`, and an invoke call whose path matches no route answers 404. `RespondBytes(data, "image/png")` sends raw bytes (base64 on Lambda). `Prepare(fn)` runs once before the first event and retries after a failure (HTTP events answer 500 meanwhile).
- `WithSchedule("0 * * * *", map[string]string{...})` (validated like the TypeScript `cron` tag) and `OnEvent("order.created")` mark a route's handler as a scheduled or bus-event target. `LambdaHandler` runs those events through it: the only route declaring a schedule (or the first declaring the event's type; `LambdaRoute(name)` picks one explicitly), with `Request.Event` set for bus events. A scheduled run answering 400 or more, or a bus run answering 500 or more, returns an error so Lambda retries. `Respond(..., WithCookie(v))` sets each Set-Cookie header separately.
- `functions.WithArtifact("build/app.zip", functions.WithArchitecture("arm64"))` as a router option names the zip built from this program; `cloudgear generate` reads it from the source and deploys it as the function for every route. The path MUST be a string literal or a constant of the same file, MUST be inside the project, and is relative to the directory of the setup file. `functions.WithEntryPoint` names the function a `gcp` artifact registers with `functions.HTTP` (default "handler").
- On provider `gcp` the artifact is a source zip with `go.mod` at its top level, built by Cloud Functions (not a Lambda binary). `functions.WithRuntime("go127")` (`go126` or `go127`, default `go127`) and `functions.WithEntryPoint("handler")` (the name given to `functions.HTTP`, default `handler`) describe it; `WithArchitecture` does not apply and `generate --build` MUST NOT be used.
- `functions.HTTP("Handler", router.GcpHandler())` (from the Functions Framework) serves Cloud Functions HTTP requests through the same routes, invoke protocol included. It never trusts the forwarded context, and `Prepare(fn)` applies. The router's rate limit does not apply behind `GcpHandler`. Repeated `Cookie` headers join with "; ", and a body that is not valid UTF-8 reaches the handler as raw bytes. A response header or cookie holding CR or LF answers 500. Schedules and bus events have no GCP entry point. `router.Foreign(method, path, ForeignHandler{Zip: "./x.zip"})` declares a handler built elsewhere; in process it answers 500.
- With deployed endpoints (`CLOUDGEAR_ENDPOINTS`, `WithEndpoints`, or `.cloudgear/endpoints.json`) the router runs in `Remote` mode: after authentication it posts `{input, context, request}` to the route's function URL, SigV4-signed for `iam` authentication (credentials from `WithCredentials` or the AWS default chain, region from the URL, `WithRegion` or `AWS_REGION`), and relays the answer; failures answer 502. `WithTokenHeader` forwards the header of a token the function verifies itself. `WithMode(Local)` keeps handlers in process.
- A `nil` handler result answers with no body, as `undefined` does in TypeScript; JSON encoding is Go's (`encoding/json`): sorted map keys, `null` for a nil slice, base64 for `[]byte`, and an error for NaN or Inf.
- Paths are matched as received; the router does not clean dot segments, so mount it behind `http.ServeMux` (which does) when that matters.
- `Listen(addr)` serves the routes (nothing inside Lambda) and returns `URLs()`; `URLFrom(name, params)` fills a route's path parameters; `Fetch(ctx, name, FetchOptions{...})` calls a route by name, `FetchPath(ctx, "/items/1?x=1", ...)` by path and query (hosts are refused), and `FetchVia(ctx, cdnBase, input, ...)` through a CDN, adding the payload digest header. In `Remote` mode with function URLs, `FetchPath` posts the invoke payload to the function. `WithCert(domain)` serves a Cert's domain through API Gateway.

## dns

```go
d, _ := dns.New("aws", "www.example.com") // zone defaults to the registrable domain
_ = d.Upsert(ctx, dns.Record{Name: "www.example.com", Type: dns.CNAME, Values: []string{"x.net"}, TTL: 300})
record, _ := d.Get(ctx, "www.example.com", dns.CNAME)
_ = d.Remove(ctx, "www.example.com", dns.CNAME)
```

- Providers: `aws` (Route 53, public zones only), `gandi` (LiveDNS v5, TTL clamped to 300..2592000) and `vercel` (Vercel DNS, TTL clamped to 60..2147483647). `RegisterDriver` adds others.
- Options: `WithZone`, `WithToken`, `WithTokenSource`, `WithManageZone` (aws only), `WithDriver`.
- Gandi reads `GANDI_TOKEN` or `GANDI_API_KEY` when no token is given.
- Vercel reads `VERCEL_TOKEN` when no token is given, and `VERCEL_TEAM_ID` or `VERCEL_TEAM_SLUG` to act for a team. Vercel keeps one record per value, so an upsert lists the zone, then patches, creates and deletes records until the name and type hold exactly the given values; `TXT` values are sent unquoted and `CNAME` values with a trailing dot.
- `CLOUDGEAR_DNS_DRIVER=memory` selects a process-wide in-memory driver for tests; `ResetMemory` clears it.
- Names are normalised like the TypeScript package; a record outside the zone is an error.
- Route 53 returns a record name with each byte outside `a-z`, `0-9`, `-`, `_` and `.` as a three-digit octal escape, such as `\100` for `@`. The DNS drivers decode only the wildcard escape `\052`, so a record whose name holds any other escape is not matched by name and `get`, `upsert` and `remove` do not see it.
- `Record.TTL` 0 means the default of 300 seconds; Route 53 uses `us-east-1` when no region is configured (the same default in TypeScript, from `AWS_REGION`, then `AWS_DEFAULT_REGION`, and Python). Route 53 lookups escape wildcard names as `\052` and page through the record sets.

## cdn

```go
d, _ := dns.New("aws", "www.example.com")
cert, _ := cdn.NewCert("aws", d)
site, _ := cdn.New("aws", cert, cdn.Options{Bucket: bucket}) // or Router: router
url, _ := site.URL(ctx)                                       // fails until deployed
res, _ := site.Fetch(ctx, "index.html", functions.FetchOptions{})
info, _ := site.Status(ctx)
```

- `New` checks that the provider, bucket, router and certificate agree, that a wildcard certificate has a `Domain` covered by exactly one label, and that gcp options are not CloudFront-only.
- `URL` reads `.cloudgear/endpoints.json` (`cdns`, `cdn`, or an `api` served through CloudFront), then asks the provider.
- A bucket origin is read-only (GET and HEAD, redirects not followed); a router origin goes through `Router.FetchVia`.
- Drivers: ACM, CloudFront and GCP (Certificate Manager and forwarding rules). `RegisterCertDriver` and `RegisterDriver` add others.
- `CLOUDGEAR_CERT_DRIVER=memory` and `CLOUDGEAR_CDN_DRIVER=memory` select in-memory drivers; `ResetMemory` clears them.

## instance, network, registry, stream, database, iam

Declarations only: each constructor validates what the TypeScript class validates, in the same order and with the same messages, and records it. Constructing does nothing else.

```go
vpc, err := network.New("aws", network.WithVPC("vpc-0123456789abcdef0"), network.WithSubnets([]string{"subnet-0123456789abcdef0"}))
box, err := instance.New("aws", "web", instance.WithSize("small"), instance.WithNetwork(vpc))
repo, err := registry.New("aws", "team/web", registry.WithKeepUntaggedDays(30))
events, err := stream.New("aws", "events", stream.WithMode(stream.OnDemand))
db, err := database.New("neon", "app", database.WithRegion("aws-us-east-1"), database.WithPostgres(16))
policy, err := iam.New("aws", iam.Options{Name: "reader", Document: iam.Document{"Version": "2012-10-17", "Statement": ...}})
```

- The recorded options are in the `Options` field; a nil pointer means unset. An empty, non-nil `WithSubnets` or `WithSecurityGroups` list is declared and rejected, as in TypeScript.
- `registry.WithKeepUntaggedForever()` is the TypeScript `keepUntaggedDays: false`.
- Constants: `instance.Sizes`, `instance.MaxUserDataBytes`, `network.MaxSubnets`, `network.MaxSecurityGroups`, `registry.DefaultKeepUntaggedDays`, `stream.DefaultShards`, `stream.DefaultRetentionHours`, `database.Providers`, `database.Sizes`, `database.PostgresVersions`, `iam.MaxPolicyChars`.
- Validators return an error: `registry.AssertRepositoryName`, `stream.AssertStreamName`, `database.AssertDatabaseName`, `database.AssertRegionID`, `iam.AssertPolicyName`, `iam.AssertPolicyDocument(document, name)` and `iam.BroadStatements(document)`.
- The generated `NETWORK_FIELDS`, `POLICY_FIELDS` and `POLICY_PROVIDERS` lists are not ported. Whole-number options are `int`, so a fractional `diskGb` cannot be expressed.

## debug

Writes `[cg:debug HH:MM:SS.mmm] scope: message {data}` lines while `CG_DEBUG` is `1`, `true`, `yes` or `on` (any case); it is read on every call.

```go
debug.Debug("blob", "get", map[string]any{"key": key, "token": token}) // token is written as "[redacted]"
debug.DebugLazy("blob", "list", func() map[string]any { return map[string]any{"n": expensive()} })
debug.SetSink(func(line string) { ... }) // nil restores stderr
```

- `debug.Redact` hides values under sensitive keys, shortens strings past 160 UTF-16 units, keeps 10 list items and 3 levels, like the TypeScript `redact`.
- `debug.ErrorSummary` never quotes a JSON parse error. `timed` is not ported.

## core

`go/functions` has `JWTAuth` but no authorization combinators; `go/core` adds them for `functions.Handler`.

```go
admin := core.AllOf(core.Authenticated(), core.ClaimEquals("role", "admin"))
err = router.URL("DELETE", "/items/{id}", core.Guard(admin)(deleteItem))
```

- `Authenticated`, `Claim` (presence), `ClaimEquals`, `ClaimMatches`, `AllOf`, `AnyOf` and `Not` return a `core.Check`, which may return an error that `Guard` passes on.
- `ClaimEquals` is strict like `===`: numbers compare by value, a string never equals a number, and `nil` matches a JSON null.
- `Guard` answers 403 for an authenticated caller and 401 with `www-authenticate: Bearer` otherwise.

## declaration options

- `table.Schema.TTLAttribute` is checked like the TypeScript `ttlAttribute`: a valid attribute name that is not a key. An empty string means unset; TypeScript rejects `""`.
- `cache.New` takes `WithEngine` (valkey, redis, memcached) and `WithSize` (micro, small, medium); defaults are `DefaultEngine` and `DefaultSize`.
- A `gcp` blob store needs `import _ "github.com/elaous/cloudgear/go/blob/gcs"`.
- In `mail`, an empty `Text`, `HTML` or `From` means unset; TypeScript treats `""` as a value.
