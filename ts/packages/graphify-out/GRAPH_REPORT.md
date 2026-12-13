# Graph Report - packages  (2026-12-13)

## Corpus Check
- 81 files · ~24,586 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 435 nodes · 640 edges · 27 communities (22 shown, 5 thin omitted)
- Extraction: 100% EXTRACTED · 0% INFERRED · 0% AMBIGUOUS · INFERRED: 3 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `e0047ed1`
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
- findUp
- cdn/index.ts
- aws.ts
- cache/index.ts
- VercelResponse
- BlobStore
- CDN
- secrets/schema.gen.ts
- createHandler
- Cert
- iam/index.ts
- gcp-names.ts
- resolveInput
- ProviderOptions
- readDeployedCdn
- CdnRouter
- network/schema.gen.ts

## God Nodes (most connected - your core abstractions)
1. `FunctionRouter` - 29 edges
2. `VercelResponse` - 18 edges
3. `BlobStore` - 17 edges
4. `createHandler()` - 11 edges
5. `Route53DnsDriver` - 9 edges
6. `withDebug()` - 8 edges
7. `CDN` - 8 edges
8. `GandiDnsDriver` - 8 edges
9. `Mailer` - 8 edges
10. `EventBus` - 8 edges

## Surprising Connections (you probably didn't know these)
- `CdnOptions` --references--> `BlobStore`  [EXTRACTED]
  cdn/index.ts → blob/index.ts
- `CdnOptions` --references--> `ProviderOptions`  [EXTRACTED]
  cdn/index.ts → blob/index.ts
- `CertOptions` --references--> `ProviderOptions`  [EXTRACTED]
  cdn/index.ts → blob/index.ts
- `RouteOptions` --references--> `VercelResponse`  [EXTRACTED]
  functions/router.ts → functions/vercel.ts

## Import Cycles
- None detected.

## Communities (27 total, 5 thin omitted)

### Community 1 - "table/schema.gen.ts"
Cohesion: 0.40
Nodes (4): TABLE_DEFAULTS, TABLE_FIELDS, TABLE_KEY_TYPES, TABLE_PROVIDERS

### Community 2 - "functions/schema.gen.ts"
Cohesion: 0.18
Nodes (10): ACCESS_FIELDS, AUTHENTICATIONS, FUNCTION_ROUTER_FIELDS, FUNCTION_ROUTER_ROUTE_FIELDS, RESPONSE_KINDS, ROUTE_METHODS, ROUTER_MODES, ROUTER_PROVIDERS (+2 more)

### Community 3 - "router.ts"
Cohesion: 0.05
Nodes (23): Authentication, CompiledRoute, DEFAULT_ENDPOINTS_FILE, EndpointAuth, Endpoints, EndpointsFile, EnvOption, EventOption (+15 more)

### Community 4 - "mail/index.ts"
Cohesion: 0.09
Nodes (10): ADDRESS, addressDomain(), Mailer, MailerOptions, MAX_BODY_BYTES, MAX_RECIPIENTS, SendMail, DMARC_POLICIES (+2 more)

### Community 5 - "events/index.ts"
Cohesion: 0.08
Nodes (8): DEFAULT_SOURCE, EventBus, EventBusOptions, EventMatch, EventTrigger, EVENT_BUS_FIELDS, EVENT_PROVIDERS, EVENT_TRIGGER_FIELDS

### Community 6 - "FunctionRouter"
Cohesion: 0.13
Nodes (4): addCdnDigest(), boundedRequest(), forwardedClient(), FunctionRouter

### Community 7 - "blob/index.ts"
Cohesion: 0.06
Nodes (29): assertBuildCommand(), assertCorsRules(), assertGlobs(), assertSiteFiles(), assertStrings(), assertWebSiteDocuments(), BLOB_OPERATIONS, BlobAccess (+21 more)

### Community 8 - "cdn/schema.gen.ts"
Cohesion: 0.29
Nodes (6): CDN_FIELDS, CDN_PROVIDERS, CERT_FIELDS, CERT_PROVIDERS, METHOD_ROUTINGS, PRICE_CLASSES

### Community 9 - "gandi.ts"
Cohesion: 0.09
Nodes (8): createGandiDriver(), format(), GandiDnsDriver, GandiOptions, createRoute53Driver(), format(), Route53DnsDriver, SendClient

### Community 10 - "findUp"
Cohesion: 0.67
Nodes (3): findUp(), readEndpoints(), scriptPath()

### Community 11 - "cdn/index.ts"
Cohesion: 0.08
Nodes (3): PriceClass, RouteFetchInit, SUPPORTED_PROVIDERS

### Community 12 - "aws.ts"
Cohesion: 0.08
Nodes (6): BusEvent, FunctionUrlEvent, FunctionUrlResult, HandlerOptions, Resolved, ScheduledEvent

### Community 13 - "cache/index.ts"
Cohesion: 0.13
Nodes (14): assertCacheName(), Cache, CACHE_ENGINES, CACHE_PROVIDERS, CACHE_SIZES, CacheEngine, CacheOptions, CacheProvider (+6 more)

### Community 14 - "VercelResponse"
Cohesion: 0.11
Nodes (7): RouteOptions, isUtf8(), parseCookies(), VercelRequest, VercelRequestInit, VercelRequestQuery, VercelResponse

### Community 15 - "BlobStore"
Cohesion: 0.15
Nodes (4): BlobStore, normalizeBlobPath(), withDebug(), run()

### Community 16 - "CDN"
Cohesion: 0.25
Nodes (4): assertProvider(), CDN, objectPath(), trimTrailingSlashes()

### Community 17 - "secrets/schema.gen.ts"
Cohesion: 0.33
Nodes (5): SECRET_PROVIDERS, SECRET_REF_FIELDS, SECRET_SERVICES, SECRET_STORE_DEFAULTS, SECRET_STORE_FIELDS

### Community 18 - "createHandler"
Cohesion: 0.24
Nodes (10): createHandler(), prepare(), runAsync(), isBusEvent(), isScheduled(), json(), lowerCaseKeys(), representableHeaders() (+2 more)

### Community 20 - "iam/index.ts"
Cohesion: 0.15
Nodes (11): assertPolicyDocument(), assertPolicyName(), broadStatements(), hasBucketWildcard(), MAX_POLICY_CHARS, Policy, PolicyDocument, PolicyOptions (+3 more)

### Community 22 - "resolveInput"
Cohesion: 0.50
Nodes (3): isOriginalRequest(), paramsFor(), resolveInput()

### Community 23 - "ProviderOptions"
Cohesion: 0.67
Nodes (3): ProviderOptions, CdnOptions, CertOptions

### Community 24 - "readDeployedCdn"
Cohesion: 0.67
Nodes (3): findUp(), readDeployedCdn(), servesRouter()

## Knowledge Gaps
- **5 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `FunctionRouter` connect `FunctionRouter` to `router.ts`?**
  _High betweenness centrality (0.087) - this node is a cross-community bridge._
- **Should `router.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.046511627906976744 - nodes in this community are weakly interconnected._
- **Why does `VercelResponse` connect `VercelResponse` to `router.ts`, `FunctionRouter`?**
  _High betweenness centrality (0.055) - this node is a cross-community bridge._
- **Should `mail/index.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.08817204301075268 - nodes in this community are weakly interconnected._
- **Why does `BlobStore` connect `BlobStore` to `cdn/index.ts`, `ProviderOptions`, `blob/index.ts`?**
  _High betweenness centrality (0.048) - this node is a cross-community bridge._
- **Should `events/index.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.0812807881773399 - nodes in this community are weakly interconnected._
- **Should `FunctionRouter` be split into smaller, more focused modules?**
  _Cohesion score 0.12701612903225806 - nodes in this community are weakly interconnected._