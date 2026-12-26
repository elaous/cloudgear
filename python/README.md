# cloudgear (Python)

Runtime clients for resources that cloudgear manages. The distribution is `cloudgear`; install `cloudgear[aws]` to use the AWS drivers.

Install from GitHub: `pip install "cloudgear[aws] @ git+https://github.com/elaous/cloudgear.git@vX.Y.Z#subdirectory=python"`; see [docs/install.md](../docs/install.md).

## Table

```python
from cloudgear import Table, TableKey

orders = Table("aws", "orders", partition_key="customer", sort_key="order")

orders.put({"customer": "a", "order": "1", "total": 5}, if_not_exists=True)
orders.get(TableKey("a", "1"))
page = orders.query("a", sort_begins_with="2025-", limit=50)
orders.query("a", limit=50, start_after=page.next)
orders.delete(TableKey("a", "1"))
```

- The functions that use the table get `CLOUDGEAR_TABLE_<NAME>` from the Go CLI; set it yourself to run locally.
- `CLOUDGEAR_TABLE_DRIVER=memory` keeps items in process, for tests. A `None` attribute, at any depth, is stored as DynamoDB NULL and read back as `None`, as in TypeScript and Go.
- Keys, limits, item size and options are checked with the same messages as the TypeScript and Go clients.
- Numbers read back as `int` when whole, otherwise `float`.

```

## Mailer

```python
from cloudgear import Mailer

mailer = Mailer("aws", "example.com", sender="team@example.com")
mailer.send(to="ann@example.org", subject="Hello", text="Hi Ann", tags={"kind": "welcome"})
```

- The sender is `CLOUDGEAR_MAILER_<DOMAIN>`, else `sender`, else `noreply@<domain>`; it MUST be on the domain.
- `CLOUDGEAR_MAIL_DRIVER=memory` keeps messages in process (`cloudgear.drivers.memory_mail.memory_mail()`).

```

## EventBus

```python
from cloudgear import EventBus

bus = EventBus("aws", name="orders")
bus.publish("order.created", {"id": "1"}, source="shop")
```

- The bus name is in `CLOUDGEAR_EVENTBUS_<NAME>`; without `name` the bus is the account default bus.
- `CLOUDGEAR_EVENTS_DRIVER=memory` keeps events in process (`cloudgear.drivers.memory_events.memory_events()`).

## Cache

```python
from cloudgear import Cache

sessions = Cache("aws", "sessions")
sessions.host, sessions.port  # from CLOUDGEAR_CACHE_SESSIONS=host:port
```

It has no client of its own: connect with the Redis or memcached client you use.

```

## SecretStore

```python
from cloudgear import SecretStore

store = SecretStore("aws", service="secretsmanager")
key = store.path("/app/prod").get("API_KEY")
```

- `get` reads an environment variable of the secret's name first, then the store; a missing secret raises `LookupError` naming the full path.
- `CLOUDGEAR_SECRETS_DRIVER=memory` keeps secrets in process (`cloudgear.drivers.memory_secrets.MemorySecretDriver`).

```
- `path(...).env(names)` declares environment bindings; `secrets_loader(bindings)` fills `os.environ` once without overwriting, and a hydrated variable serves only its own stored path.

## BlobStore

```python
from cloudgear import BlobStore

uploads = BlobStore("aws", "s3://my-bucket", path="uploads")
uploads.put("a.json", {"id": 1})
uploads.get_json("a.json")
uploads.list()
```

- The bucket name is in `CLOUDGEAR_BLOB_<NAME>`; keys are relative to the store's path. Install `cloudgear[gcp]` for Google Cloud Storage.
- `CLOUDGEAR_BLOB_DRIVER=memory` keeps objects in process (`cloudgear.drivers.memory_blob.reset_memory_blobs()`).

## functions

Declares HTTP routes and serves them in process (WSGI) or from AWS Lambda; it behaves like the TypeScript `@cloudgear/functions` `FunctionRouter` and the Go `go/functions`.

```python
from cloudgear.functions import Router, Response, Error

router = Router("aws")

@router.url("POST", "/items/{id}")
def create(data, context):
    if "name" not in data:
        raise Error(400, "name is required")
    return Response({"id": data["id"]}, status=201, cookies=["seen=1"])

app = router                       # WSGI: gunicorn app:app
lambda_handler = router.lambda_handler()
```

- `data` merges body fields, query parameters and path parameters; later ones win. `context` carries `auth`, `event` and, with `request=True`, the original `request`.
- A handler returns a value (JSON, 200), a `Response`, or raises `Error(status, message)`; any other exception answers 500 without detail. `None` means no body.
- On the router and the Lambda and GCP handlers: 404 for an unmatched path, 405 with an `Allow` header when only other methods match; HEAD falls back to a GET route without a body; a `*` route yields to a specific-method route on the same path.
- The WSGI entry reads a chunked body (no `Content-Length`) to EOF in bounded chunks, and, like the Go and TypeScript local routers, answers 413 before authentication and routing for a body over 6 MB (`MAX_BODY_BYTES`). `timeout=` and the fetch and CDN timeouts bound each socket operation, not the whole body read.
- `authenticate=` runs before every route not declared `public=True`: no principal answers 401, an exception 503. On Lambda it runs before parsing and routing.
- `rate_limit=RateLimit(100, 60, trust_proxy=True)` answers 429 with `retry-after` (per process; WSGI only). `trust_proxy` keys on the first (leftmost) `X-Forwarded-For` entry, so use it only behind a proxy that overwrites the header; behind appending proxies (ALB, API Gateway) pass `trusted_hops=n` to key on the nth entry from the right (1 is the last; a header with fewer entries, or an empty entry, gives the WSGI `REMOTE_ADDR` (brackets and zone ID dropped, IPv4-mapped form unmapped, IPv6 compressed), else the shared key "unknown"; behind a proxy or load balancer where every client arrives from the proxy's socket address that fallback puts all those clients in ONE bucket, so the limit is shared, and `trust_proxy`/`trusted_hops` need a correctly configured `X-Forwarded-For`), which implies `trust_proxy`.
- `lambda_handler(trust_context=True)` accepts the principal and original request of a router-to-function invoke call; use it only behind IAM. `schedule="0 * * * *"` and `on="order.created"` mark a route as a scheduled or bus-event target; `route=` picks one explicitly. A scheduled run answering 400 or more, or a bus run answering 500 or more, raises so Lambda retries.
- `cloudgear.auth.jwt_auth(issuer, audience=[...])` (install `cloudgear[jwt]`) verifies bearer tokens against the issuer's JWKS with asymmetric algorithms only and requires `sub`; a bad token is a 401, an unreachable JWKS a 503. Pass `header=` for a token in another header (a kid-less token uses the JWKS's only key) and `refresh_cooldown=` to bound key refetching on an unknown `kid`.
- `router.listen(port)` serves the routes in a background thread (nothing inside Lambda) and returns `router.urls()`; `router.url_from(name, params)` fills a route's path parameters; `router.fetch(name, params=, query=, body=, form=, headers=, method=)` calls a route by name, `router.fetch_path("/items/1?x=1")` by path and query (hosts are refused), and `router.fetch_via(cdn_base, name_or_path)` through a CDN with the payload digest header; each returns a `FetchResponse` (`status`, `headers`, `cookies`, `text()`, `json()`). In `remote` mode with function URLs, `fetch_path` posts the invoke payload to the function. `cert_domain=` serves a Cert's domain through API Gateway.
- `respond_bytes(data, "image/png")` sends raw bytes (base64 on Lambda); `lambda_handler(prepare=fn)` runs `fn` once before the first event and retries after a failure (HTTP events answer 500 meanwhile).
- `gcp_handler = router.gcp_handler()` is a Cloud Functions (Flask) HTTP entry point returning `(body, status, headers)`; it serves the same routes and invoke protocol, never trusts the forwarded context, and takes `prepare=fn`. The router's rate limit does not apply behind `gcp_handler`. Repeated `Cookie` headers join with "; ", and a body that is not valid UTF-8 reaches the handler as raw bytes. A response header or cookie holding CR or LF answers 500. Schedules and bus events have no GCP entry point. `router.foreign("post", "/hook", zip="./x.zip")` declares a handler built elsewhere (`architecture` is `x86_64` or `arm64`; `name=` names the route); in process it answers 500.
- With deployed endpoints (`CLOUDGEAR_ENDPOINTS`, `endpoints=`, or `.cloudgear/endpoints.json`, read by `cloudgear.endpoints.load_endpoints`) the router runs in `remote` mode: after authentication it posts `{input, context, request}` to the route's function URL, SigV4-signed for `iam` authentication (install `cloudgear[aws]`; credentials from `credentials=` or boto3's default chain, region from the URL, `region=` or `AWS_REGION`), and relays status, headers, each `Set-Cookie` and body; failures answer 502. A response body that is not text, or not valid UTF-8, is kept as bytes (`Result.raw`). The token header of a `jwt_auth` on a custom header is forwarded automatically (`token_header=` overrides). `mode="local"` keeps handlers in process; `timeout=` (default 60 seconds) is applied to each socket operation (connect, and each read or write), not to the whole call: a response whose body keeps arriving is never cut off, but a server that sends one byte just inside the timeout can hold a call open. It is not a total or headers-only deadline.

### Deploying with `cloudgear generate`

`cloudgear generate setup.py` reads the setup file statically; it never imports or runs your code and needs no Python toolchain. Name the zip you built, and the one function behind every route:

```python
router = Router("aws", artifact="build/app.zip", architecture="arm64", function_name="api", runtime="python3.13", handler="setup.handler")
```

- `artifact` is a string literal or a module constant, relative to the file that holds the call, and MUST be inside the project. `architecture` is `x86_64` (Lambda's default) or `arm64`; `function_name` defaults to the zip's name without its extension; `runtime` is `python3.11` to `python3.15` (default `python3.13`); `handler` is `module.function` (default `<setup file>.handler`, so `handler = router.lambda_handler()` in `setup.py` needs none).
- On provider `gcp` the artifact is a source zip with `main.py` at its top level (and `requirements.txt` for dependencies), built by Cloud Functions. `runtime` is still written `python3.11` to `python3.15` and `handler` is the entry point, a function name in `main.py` (default `handler`, as in `handler = router.gcp_handler()`); `architecture` is refused.
- You MUST build the zip: `generate --build` does not build Python. For example, `pip install -t build/package -r requirements.txt`, copy your code into `build/package`, and zip its contents so the handler module (`setup.py`) is at the top level of the zip.
- The route options `name=`, `public=`, `schedule=` and `on=` are read; `authenticate=`, `rate_limit=`, `router.foreign`, star imports and dynamic imports are refused. A route without `name=` is named after its function. The full list of what is read and refused is in [docs/go-cli.md](../docs/go-cli.md), "The Python front end".

```
cd python && pip install -e ".[test]" && pytest
```

## dns

```python
from cloudgear.dns import DNS, Record

d = DNS("aws", "www.example.com")  # zone defaults to the registrable domain
d.upsert(Record("www.example.com", "CNAME", ["x.net"], 300))
d.get("www.example.com", "CNAME")
d.remove("www.example.com", "CNAME")
```

- Providers: `aws` (Route 53, public zones only, `us-east-1` when no region is set), `gandi` (LiveDNS v5, TTL clamped to 300..2592000) and `vercel` (Vercel DNS, TTL clamped to 60..2147483647). `register_dns_driver` adds others.
- `token` is a string, a callable or an object with `get()`; it is resolved once, on first use.
- Gandi reads `GANDI_TOKEN` or `GANDI_API_KEY` when no token is given.
- Vercel reads `VERCEL_TOKEN` when no token is given, and `VERCEL_TEAM_ID` or `VERCEL_TEAM_SLUG` to act for a team. Vercel keeps one record per value, so an upsert lists the zone, then patches, creates and deletes records until the name and type hold exactly the given values; `TXT` values are sent unquoted and `CNAME` values with a trailing dot.
- `CLOUDGEAR_DNS_DRIVER=memory` selects a process-wide in-memory driver; `reset_memory()` clears it.
- Names are normalised like the TypeScript package; a record outside the zone raises `ValueError`.
- Route 53 returns a record name with each byte outside `a-z`, `0-9`, `-`, `_` and `.` as a three-digit octal escape, such as `\100` for `@`. The DNS drivers decode only the wildcard escape `\052`, so a record whose name holds any other escape is not matched by name and `get`, `upsert` and `remove` do not see it.

## cdn

```python
from cloudgear.cdn import CDN, Cert
from cloudgear.dns import DNS

cert = Cert("aws", DNS("aws", "www.example.com"))
site = CDN("aws", cert, bucket=bucket)  # or router=router
site.url()                              # raises until deployed
site.fetch("index.html")
site.status()
```

- The constructor checks that the provider, bucket, router and certificate agree, that a wildcard certificate has a `domain` covered by exactly one label, and that gcp options are not CloudFront-only.
- `url()` reads `.cloudgear/endpoints.json` (`cdns`, `cdn`, or an `api` served through CloudFront), then asks the provider.
- A bucket origin is read-only (GET and HEAD, redirects not followed); a router origin goes through `Router.fetch_via`.
- Drivers: ACM, CloudFront (boto3) and GCP (Certificate Manager and forwarding rules, through `google-auth`). `register_cert_driver` and `register_cdn_driver` add others.
- `CLOUDGEAR_CERT_DRIVER=memory` and `CLOUDGEAR_CDN_DRIVER=memory` select in-memory drivers; `reset_memory()` clears them.

## instance, network, registry, stream, database, iam

Declarations only: each class validates what the TypeScript class validates, in the same order and with the same messages, and records it. Constructing does nothing else. Options are keyword arguments in snake_case and `None` means unset.

```python
from cloudgear.database import Database
from cloudgear.iam import Policy
from cloudgear.instance import Instance
from cloudgear.network import Network
from cloudgear.registry import Registry
from cloudgear.stream import Stream

vpc = Network("aws", vpc="vpc-0123456789abcdef0", subnets=["subnet-0123456789abcdef0"])
box = Instance("aws", "web", size="small", network=vpc)
repo = Registry("aws", "team/web", keep_untagged_days=30)  # False leaves lifecycle policies alone
events = Stream("aws", "events", mode="on-demand")
db = Database("neon", "app", region="aws-us-east-1", postgres=16)
policy = Policy("aws", name="reader", document={"Version": "2012-10-17", "Statement": ...})
```

- Constants: `INSTANCE_SIZES`, `MAX_USER_DATA_BYTES`, `MAX_SUBNETS`, `MAX_SECURITY_GROUPS`, `DEFAULT_KEEP_UNTAGGED_DAYS`, `DEFAULT_SHARDS`, `DEFAULT_RETENTION_HOURS`, `DATABASE_PROVIDERS`, `DATABASE_SIZES`, `POSTGRES_VERSIONS` and `MAX_POLICY_CHARS`.
- Validators raise `ValueError`: `assert_repository_name`, `assert_stream_name`, `assert_database_name`, `assert_region_id`, `assert_policy_name`, `assert_policy_document(document, name)` and `broad_statements(document)`.
- Whole-number options follow `Number.isInteger`: `2.0` passes, `1.5` and booleans do not. The generated `NETWORK_FIELDS`, `POLICY_FIELDS` and `POLICY_PROVIDERS` lists are not ported.

## debug

`cloudgear.debug` writes `[cg:debug HH:MM:SS.mmm] scope: message {data}` lines to stderr while `CG_DEBUG` is `1`, `true`, `yes` or `on` (any case); it is read on every call.

```python
from cloudgear.debug import debug, error_summary, is_debug, redact, set_debug_sink

debug("blob", "get", {"key": key, "token": token})  # token is written as "[redacted]"
debug("blob", "list", lambda: {"n": expensive()})   # built only when debugging is on
set_debug_sink(print)                               # no argument restores stderr
```

- `redact` hides values under sensitive keys, shortens strings past 160 UTF-16 units, keeps 10 list items and 3 levels, like the TypeScript `redact`.
- `error_summary` never quotes a `json.JSONDecodeError`. `timed` is not ported.

## core

`cloudgear.auth` has `jwt_auth` but no authorization combinators; `cloudgear.core` adds them for router handlers.

```python
from cloudgear.core import all_of, authenticated, claim, guard

@router.url("DELETE", "/items/{id}")
@guard(all_of(authenticated(), claim("role", "admin")))
def delete_item(data, context): ...
```

- `authenticated()`, `claim(name, expected)`, `all_of`, `any_of` and `not_` return a check `(data, context) -> bool`; `claim` with no `expected` tests presence and a callable `expected` is a predicate.
- Equality is strict like `===`: booleans are not numbers, a string never equals a number, and `None` matches a JSON null.
- `guard` answers 403 for an authenticated caller and 401 with `www-authenticate: Bearer` otherwise.

## driver registries

- `register_table_driver`, `register_mail_driver`, `register_event_driver` and `register_blob_driver` set the driver of a provider; the factories take `(table_name, schema, region)`, `(region)`, `(region)` and `(location, region)`.
- `register_secret_driver(provider, service, factory)` sets the driver of a secret service; the factory takes `(service, region, kms_key)`.
- `cloudgear.driver_suite` tests a blob, secret, table or DNS driver; see [Drivers](https://github.com/elaous/cloudgear/blob/main/docs/drivers.md).
- `Cache(provider, name, engine=..., size=...)` validates the engine (valkey, redis, memcached) and size (micro, small, medium); defaults are `valkey` and `micro`.
- Registered factories only run for providers the class accepts (`aws` for table, mail, events and secrets; `aws`, `gcp` and `azure` for blob), and secret services `ssm` and `secretsmanager`.
