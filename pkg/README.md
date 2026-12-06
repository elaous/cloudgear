# cloudgear Go libraries

`github.com/elaous/cloudgear/pkg/<package>`, one module for the runtime libraries of the Go ecosystem.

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
- Loading declared bindings into the environment at start-up belongs to the functions runtime and is not part of this package.
- `Path.Env(names)` declares environment bindings; `secrets.Loader(bindings, nil)` fills the environment once without overwriting, and a hydrated variable serves only its own stored path.

## blob

Reads and writes objects in a bucket, or a path in one: S3 on aws, and Google Cloud Storage on gcp with `import _ "github.com/elaous/cloudgear/pkg/blob/gcs"`. It behaves like the TypeScript `@cloudgear/blob` `BlobStore`.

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
- An unmatched path answers 404; a matched path with no accepting method answers 405; a `*` route yields to a specific-method route on the same path.
- `WithAuthenticator` runs before every route not marked `Public()`: no principal answers 401, an error answers 503.
- `JWTAuth(JWTOptions{Issuer: ..., Audience: ...})` verifies bearer tokens against the issuer's JWKS with asymmetric algorithms only and requires `sub`; a bad token is a 401, an unreachable JWKS a 503.
- `WithRateLimit(RateLimit{Limit: 100, Window: time.Minute, TrustProxy: true})` answers 429 with `retry-after`; counters are per process and bounded to 10,000 clients.
- `LoadEndpoints(provider, file)` reads `CLOUDGEAR_ENDPOINTS`, `CLOUDGEAR_ENDPOINTS_FILE` or the nearest `.cloudgear/endpoints.json`, stopping at the project root.
- `lambda.Start(router.LambdaHandler())` (from `aws-lambda-go`) serves function URL events through the router's routes, including the router-to-function invoke protocol (`InvokeContentType`); `TrustContext()` accepts the principal and original request such a call carries and is safe only behind IAM. HEAD falls back to a GET route without a body.
- The authenticator runs before request parsing and the 404, so an unauthenticated caller gets 401 for every path except `Public()` routes. The router's rate limit does not apply behind `LambdaHandler`, and an invoke call whose path matches no route answers 404. `RespondBytes(data, "image/png")` sends raw bytes (base64 on Lambda). `Prepare(fn)` runs once before the first event and retries after a failure (HTTP events answer 500 meanwhile).
- `WithSchedule("0 * * * *", map[string]string{...})` (validated like the TypeScript `cron` tag) and `OnEvent("order.created")` mark a route's handler as a scheduled or bus-event target. `LambdaHandler` runs those events through it: the only route declaring a schedule (or the first declaring the event's type; `LambdaRoute(name)` picks one explicitly), with `Request.Event` set for bus events. A scheduled run answering 400 or more, or a bus run answering 500 or more, returns an error so Lambda retries. `Respond(..., WithCookie(v))` sets each Set-Cookie header separately.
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

- Providers: `aws` (Route 53, public zones only) and `gandi` (LiveDNS v5, TTL clamped to 300..2592000). `RegisterDriver` adds others.
- Options: `WithZone`, `WithToken`, `WithTokenSource`, `WithManageZone` (aws only), `WithDriver`.
- Gandi reads `GANDI_TOKEN` or `GANDI_API_KEY` when no token is given.
- `CLOUDGEAR_DNS_DRIVER=memory` selects a process-wide in-memory driver for tests; `ResetMemory` clears it.
- Names are normalised like the TypeScript package; a record outside the zone is an error.
- `Record.TTL` 0 means the default of 300 seconds; Route 53 uses `us-east-1` when no region is configured.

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

## declaration options

- `table.Schema.TTLAttribute` is checked like the TypeScript `ttlAttribute`: a valid attribute name that is not a key. An empty string means unset; TypeScript rejects `""`.
- `cache.New` takes `WithEngine` (valkey, redis, memcached) and `WithSize` (micro, small, medium); defaults are `DefaultEngine` and `DefaultSize`.
- A `gcp` blob store needs `import _ "github.com/elaous/cloudgear/pkg/blob/gcs"`.
- In `mail`, an empty `Text`, `HTML` or `From` means unset; TypeScript treats `""` as a value.
