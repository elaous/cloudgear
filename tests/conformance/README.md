# Conformance fixtures

Each JSON file holds cases that the TypeScript, Go and Python runtimes MUST all pass.
The TypeScript package is the oracle: a case MUST pass `bun test` before it is added.

| Fixture | TypeScript runner | Go runner | Python runner |
| --- | --- | --- | --- |
| `dns.json` | `ts/tests/conformance-dns.test.ts` | `go/dns/conformance_test.go` | `python/tests/test_conformance_dns.py` |
| `cdn.json` | `ts/tests/conformance-cdn-secrets.test.ts` | `go/cdn/conformance_test.go` | `python/tests/test_conformance_cdn_secrets.py` |
| `secrets.json` | `ts/tests/conformance-cdn-secrets.test.ts` | `go/secrets/conformance_test.go` | `python/tests/test_conformance_cdn_secrets.py` |
| `functions.json` | `ts/tests/conformance-functions.test.ts` | `go/functions/conformance_test.go` | `python/tests/test_conformance_functions.py` |
| `declarations.json` | `ts/tests/conformance-declarations.test.ts` | `go/declarations_conformance_test.go` | `python/tests/test_conformance_declarations.py` |
| `blob.json` | `ts/tests/conformance-blob.test.ts` | `go/blob/conformance_test.go` | `python/tests/test_conformance_blob.py` |
| `cache.json` | `ts/tests/conformance-cache.test.ts` | `go/cache/conformance_test.go` | `python/tests/test_conformance_cache.py` |
| `events.json` | `ts/tests/conformance-events.test.ts` | `go/events/conformance_test.go` | `python/tests/test_conformance_events.py` |
| `mail.json` | `ts/tests/conformance-mail.test.ts` | `go/mail/conformance_test.go` | `python/tests/test_conformance_mail.py` |
| `table.json` | `ts/tests/conformance-table.test.ts` | `go/table/conformance_test.go` | `python/tests/test_conformance_table.py` |
| `cron.json` | `ts/tests/conformance-cron.test.ts` | `go/functions/cron_router_conformance_test.go` | `python/tests/test_conformance_cron_router.py` |
| `drivers.json` | `ts/tests/driver-suite.test.ts` | `go/driversuite/driversuite_test.go` and `driversuite_test.go` in `secrets`, `table` and `dns` | `python/tests/test_driver_suite.py` |
| `router.json` | `ts/tests/conformance-router.test.ts` | `go/functions/cron_router_conformance_test.go` | `python/tests/test_conformance_cron_router.py` |

`drivers.json` holds the driver suite: steps to run against a blob, secrets, table or DNS driver, each with the `out` it returns. `{run}` is a name unique to the run and `{zone}` the DNS zone. The libraries ship copies, because this directory is not part of them; after a change you MUST copy the file, and each runner fails when its copy differs:

```sh
for dir in ts/packages/driver-suite go/driversuite python/src/cloudgear/driver_suite; do cp tests/conformance/drivers.json $dir/; done
```

`dns.json` also holds `vercel`: a Vercel DNS driver call (`upsert`, `get` or `remove`) against a fake API serving `pages` of records, and the `calls` it makes (method, path without query, body) or the `error` it raises. The TypeScript, Go and Python runtimes and `cli/internal/drivers/dns/vercel_conformance_test.go` run it.

The Go CLI keeps its own copies of the blob URI, bucket-name and path checks; `cli/internal/analyze/blob_conformance_test.go` runs `blob.json` against them.

An `error` value is a substring of the expected message. New fixtures SHOULD cover behaviour the three implementations could drift on: input normalisation, validation and error texts.

A lone `%` in a CDN object path is left out of `cdn.json`: TypeScript keeps it raw, while Go and Python escape it to `%25` because their HTTP clients reject a malformed escape.

JSON cannot carry a lone surrogate, so `cdn.json` omits it; Python replaces it with U+FFFD like TypeScript, and a Python unit test covers it. `error` is a substring of the message, so only that part of an error text is contractual.

`declarations.json` covers the declaration half of `instance`, `network`, `registry`, `stream`, `database` and `iam`, plus `redact` of `debug`. Name validators map `in` to `out` (the name itself). A constructor case holds `{provider, name, options}` (`{provider, options}` for `network`, `{provider, name, document}` for `policy`) with camelCase options as in TypeScript, and `out` is `true` when construction succeeds. Go builds the options with `With...` functions and Python passes snake_case keyword arguments. Whole-number options are integers in the fixture, and the size limits of `userData` and a policy document are covered by each language's own tests.

`functions.json` also holds `gcp` (a Cloud Functions request, with `rawBody` as UTF-8 text or `rawBase64`, normalized to the function URL event; `out.headers` are lower-cased), `result` (a handler output with optional `status` and `headers` mapped to the wire result; an absent or `null` `body` is no body: a handler returning `undefined`, `null`, `None` or `nil` answers an empty body in all three, with no `content-type` added, so the JSON document `null` cannot be returned) and `region` (the AWS region a function URL names, or null). Parsed object bodies of Express requests are covered only by the TypeScript tests.

`cache.json`, `events.json`, `mail.json`, `table.json`, `cron.json` and `router.json` run the clients with a recording or no-op driver, so no case needs the network or credentials. Placeholders keep large inputs out of the files: `{"$repeat": {"unit", "count", "suffix"}}` is a string, `{"$list": {"unit", "count"}}` an array, `{"$hex": "00ff"}` bytes, `{"$number": "NaN"}` a non-finite number and `{"$tags": n}` a map of n tags. The runners expand them with `ts/tests/conformance-support.ts`, `go/internal/conformance` and `python/tests/conformance_support.py`.

Table attribute names reject the whitespace JavaScript's `\s` matches: Python now accepts U+001C to U+001F, which its own `\s` rejected, and Go now rejects U+000B, which its `\s` lacked. Route names are matched against URL schemes with ASCII letters and digits only, so `\u212a://x` is a plain name in all three.

The fixtures leave out what the languages cannot share: Go treats an empty string option, body or `SortBeginsWith` as unset and a query `Limit` of 0 as no limit, Python requires bytes for a binary-key `sort_begins_with`, `toEventBridgeCron` exists only in TypeScript, and TypeScript does not validate schedules when a route is declared because it reads them from decorators.

`router.json` also holds `rateLimitClient` (a router with a limit of 1 per window, a sequence of requests, each an `X-Forwarded-For` value (or null for none) or an object `{xff, peer}` that also sets the socket peer address, and the status each request gets on a router without routes: 404 until the key repeats, then 429; `trustProxy` keys on the first entry, `trustedHops: n` on the nth from the right, falling back to the peer address, else the shared key "unknown", when that entry is missing or empty; a request without a usable entry and peer shares "unknown"; a peer is normalized before keying: port, brackets and zone ID dropped, IPv4-mapped form unmapped, IPv6 compressed lowercase, so `::1` and `0:0:0:0:0:0:0:1` share a bucket. Behind a proxy where every client has the proxy's socket address the fallback puts them all in one bucket) and `dispatch` (routes, one request, and the expected `status`, `Allow` header and body of the local router, the Lambda handler and the GCP handler). In `dispatch`, HEAD is answered by a GET route with an empty body, a `*` route answers HEAD without a body, and a 405 lists the declared methods in the order GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS, with HEAD added when GET is declared. The Lambda and GCP entry points send the same 405 and `Allow` as the local routers for a path whose routes do not accept the method; an unmatched path is 404 everywhere. Authentication on the entry points runs before routing, so a 405 there needs a passing token. `malformedPath` holds paths with an invalid percent escape on a parameterized route, which answer 400 "Malformed path" whatever the method; the Go runner covers only the Lambda entry point, because `httptest.NewRequest` rejects such a path.

`blob.json` also holds `getText`: the object bytes as `inBase64` and the text `getText` returns, with a leading byte order mark removed and each maximal invalid UTF-8 subpart replaced by U+FFFD.

The fixtures leave out what needs a network or a provider client: the JWT verification paths (a token without `kid` is accepted when the JWKS has one key, in all three languages), the remote-call body handling (a Python remote call keeps a body that is not text, or not valid UTF-8, as bytes) and the Route 53 record lookup (wildcard names are queried as `\052` and the record sets are paged). Each language covers those in its own tests. No driver decodes a Route 53 octal escape other than the wildcard `\052` (for example `\100`), so a record whose name holds one is not matched; the CLI, Go, TypeScript and Python drivers share this limit and no fixture covers it.

A GCS `put` without a content type stores the object without one, and no fixture sets a default. The local routers refuse a request body over 6 MB with 413 (Go `MaxBodyBytes`, Python `MAX_BODY_BYTES`, TypeScript `MAX_BODY_BYTES`); `router.json` `bodyLimit` checks the 413 at the limit for a body sent with a content-length (`framing: "length"`) and a chunked body without one (`"chunked"`), for an unknown `path`, for a route behind `auth: "deny"` (an authenticator that rejects everyone, giving 401 at the limit), and for a `declared` content-length over the limit with only `size` bytes sent; `bodyLimitRateLimited` sends a `sequence` to a router limited to one request per window and shows that a 413 does not count against the limit. The runners MUST set the framing explicitly. The 413 precedes rate limiting, routing and authentication in all three. A request body that fails while being read (for example a reset connection) answers 400 `Malformed request body` in all three; each language tests that itself.
