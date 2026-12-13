# Graph Report - packages  (2026-12-13)

## Corpus Check
- 81 files · ~24,955 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 457 nodes · 799 edges · 23 communities (19 shown, 4 thin omitted)
- Extraction: 99% EXTRACTED · 1% INFERRED · 0% AMBIGUOUS · INFERRED: 5 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `f3db3661`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- dns/schema.gen.ts
- table/schema.gen.ts
- functions/schema.gen.ts
- router.ts
- mail/index.ts
- events/index.ts
- FunctionRouter
- blob/index.ts
- cdn/schema.gen.ts
- gandi.ts
- cdn/index.ts
- http.ts
- cache/index.ts
- VercelResponse
- BlobStore
- CDN
- secrets/schema.gen.ts
- Cert
- iam/index.ts
- ProviderOptions
- readDeployedCdn
- CdnRouter
- network/schema.gen.ts

## God Nodes (most connected - your core abstractions)
1. `FunctionRouter` - 28 edges
2. `debug()` - 22 edges
3. `timed()` - 21 edges
4. `VercelResponse` - 20 edges
5. `createHandler()` - 18 edges
6. `BlobStore` - 17 edges
7. `errorSummary()` - 9 edges
8. `matchPath()` - 9 edges
9. `vercelRequestFrom()` - 9 edges
10. `invoke()` - 9 edges

## Surprising Connections (you probably didn't know these)
- `CdnOptions` --references--> `BlobStore`  [EXTRACTED]
  cdn/index.ts → blob/index.ts
- `createHandler()` --calls--> `debug()`  [EXTRACTED]
  functions/drivers/aws.ts → debug/index.ts
- `runAsync()` --calls--> `debug()`  [EXTRACTED]
  functions/drivers/aws.ts → debug/index.ts
- `createHandler()` --calls--> `errorSummary()`  [EXTRACTED]
  functions/drivers/aws.ts → debug/index.ts
- `run()` --calls--> `timed()`  [EXTRACTED]
  blob/index.ts → debug/index.ts

## Import Cycles
- None detected.

## Communities (23 total, 4 thin omitted)

### Community 1 - "table/schema.gen.ts"
Cohesion: 0.40
Nodes (4): TABLE_DEFAULTS, TABLE_FIELDS, TABLE_KEY_TYPES, TABLE_PROVIDERS

### Community 2 - "functions/schema.gen.ts"
Cohesion: 0.18
Nodes (10): ACCESS_FIELDS, AUTHENTICATIONS, FUNCTION_ROUTER_FIELDS, FUNCTION_ROUTER_ROUTE_FIELDS, RESPONSE_KINDS, ROUTE_METHODS, ROUTER_MODES, ROUTER_PROVIDERS (+2 more)

### Community 3 - "router.ts"
Cohesion: 0.05
Nodes (37): edgeId(), trimHyphens(), assertRouteMethod(), Handler, Method, routeKey(), RouteMethod, Authentication (+29 more)

### Community 4 - "mail/index.ts"
Cohesion: 0.09
Nodes (10): ADDRESS, addressDomain(), Mailer, MailerOptions, MAX_BODY_BYTES, MAX_RECIPIENTS, SendMail, DMARC_POLICIES (+2 more)

### Community 5 - "events/index.ts"
Cohesion: 0.08
Nodes (8): DEFAULT_SOURCE, EventBus, EventBusOptions, EventMatch, EventTrigger, EVENT_BUS_FIELDS, EVENT_PROVIDERS, EVENT_TRIGGER_FIELDS

### Community 6 - "FunctionRouter"
Cohesion: 0.10
Nodes (16): assertTimeoutMs(), debug(), DebugData, DebugSink, DEFAULT_FETCH_TIMEOUT_MS, errorSummary(), fetchWithHeaderTimeout(), isDebug() (+8 more)

### Community 7 - "blob/index.ts"
Cohesion: 0.06
Nodes (29): assertBuildCommand(), assertCorsRules(), assertGlobs(), assertSiteFiles(), assertStrings(), assertWebSiteDocuments(), BLOB_OPERATIONS, BlobAccess (+21 more)

### Community 8 - "cdn/schema.gen.ts"
Cohesion: 0.29
Nodes (6): CDN_FIELDS, CDN_PROVIDERS, CERT_FIELDS, CERT_PROVIDERS, METHOD_ROUTINGS, PRICE_CLASSES

### Community 9 - "gandi.ts"
Cohesion: 0.10
Nodes (8): createGandiDriver(), format(), GandiDnsDriver, GandiOptions, createRoute53Driver(), format(), Route53DnsDriver, SendClient

### Community 11 - "cdn/index.ts"
Cohesion: 0.08
Nodes (3): PriceClass, RouteFetchInit, SUPPORTED_PROVIDERS

### Community 12 - "http.ts"
Cohesion: 0.07
Nodes (50): BusEvent, createHandler(), prepare(), runAsync(), FunctionUrlEvent, FunctionUrlResult, HandlerOptions, isBusEvent() (+42 more)

### Community 13 - "cache/index.ts"
Cohesion: 0.13
Nodes (14): assertCacheName(), Cache, CACHE_ENGINES, CACHE_PROVIDERS, CACHE_SIZES, CacheEngine, CacheOptions, CacheProvider (+6 more)

### Community 14 - "VercelResponse"
Cohesion: 0.12
Nodes (6): isUtf8(), parseCookies(), VercelRequest, VercelRequestInit, VercelRequestQuery, VercelResponse

### Community 15 - "BlobStore"
Cohesion: 0.15
Nodes (4): BlobStore, normalizeBlobPath(), withDebug(), run()

### Community 16 - "CDN"
Cohesion: 0.25
Nodes (4): assertProvider(), CDN, objectPath(), trimTrailingSlashes()

### Community 17 - "secrets/schema.gen.ts"
Cohesion: 0.33
Nodes (5): SECRET_PROVIDERS, SECRET_REF_FIELDS, SECRET_SERVICES, SECRET_STORE_DEFAULTS, SECRET_STORE_FIELDS

### Community 20 - "iam/index.ts"
Cohesion: 0.15
Nodes (11): assertPolicyDocument(), assertPolicyName(), broadStatements(), hasBucketWildcard(), MAX_POLICY_CHARS, Policy, PolicyDocument, PolicyOptions (+3 more)

### Community 23 - "ProviderOptions"
Cohesion: 0.67
Nodes (3): ProviderOptions, CdnOptions, CertOptions

### Community 24 - "readDeployedCdn"
Cohesion: 0.67
Nodes (3): findUp(), readDeployedCdn(), servesRouter()

## Knowledge Gaps
- **4 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `timed()` connect `FunctionRouter` to `router.ts`, `mail/index.ts`, `events/index.ts`, `blob/index.ts`, `gandi.ts`, `cdn/index.ts`, `http.ts`, `BlobStore`, `CDN`, `Cert`?**
  _High betweenness centrality (0.210) - this node is a cross-community bridge._
- **Should `router.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.052244897959183675 - nodes in this community are weakly interconnected._
- **Why does `debug()` connect `FunctionRouter` to `router.ts`, `blob/index.ts`, `gandi.ts`, `cdn/index.ts`, `http.ts`, `BlobStore`, `CDN`?**
  _High betweenness centrality (0.124) - this node is a cross-community bridge._
- **Should `mail/index.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.08817204301075268 - nodes in this community are weakly interconnected._
- **Why does `VercelResponse` connect `VercelResponse` to `router.ts`, `http.ts`?**
  _High betweenness centrality (0.052) - this node is a cross-community bridge._
- **Should `events/index.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.0812807881773399 - nodes in this community are weakly interconnected._
- **Should `FunctionRouter` be split into smaller, more focused modules?**
  _Cohesion score 0.10188261351052048 - nodes in this community are weakly interconnected._