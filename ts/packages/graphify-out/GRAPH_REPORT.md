# Graph Report - packages  (2026-12-12)

## Corpus Check
- 81 files · ~24,113 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 196 nodes · 236 edges · 15 communities (11 shown, 4 thin omitted)
- Extraction: 100% EXTRACTED · 0% INFERRED · 0% AMBIGUOUS
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `eba73034`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- dns/schema.gen.ts
- table/schema.gen.ts
- functions/schema.gen.ts
- router.ts
- mail/schema.gen.ts
- events/index.ts
- FunctionRouter
- blob/schema.gen.ts
- cdn/schema.gen.ts
- EventBus
- findUp
- cache/index.ts
- secrets/schema.gen.ts
- iam/schema.gen.ts
- network/schema.gen.ts

## God Nodes (most connected - your core abstractions)
1. `FunctionRouter` - 26 edges
2. `EventBus` - 8 edges
3. `Cache` - 7 edges
4. `addCdnDigest()` - 3 edges
5. `readEndpoints()` - 3 edges
6. `findUp()` - 3 edges
7. `scriptPath()` - 3 edges
8. `assertCacheName()` - 2 edges
9. `request()` - 2 edges
10. `trimTrailingSlashes()` - 2 edges

## Surprising Connections (you probably didn't know these)
- None detected - all connections are within the same source files.

## Import Cycles
- None detected.

## Communities (15 total, 4 thin omitted)

### Community 1 - "table/schema.gen.ts"
Cohesion: 0.40
Nodes (4): TABLE_DEFAULTS, TABLE_FIELDS, TABLE_KEY_TYPES, TABLE_PROVIDERS

### Community 2 - "functions/schema.gen.ts"
Cohesion: 0.18
Nodes (10): ACCESS_FIELDS, AUTHENTICATIONS, FUNCTION_ROUTER_FIELDS, FUNCTION_ROUTER_ROUTE_FIELDS, RESPONSE_KINDS, ROUTE_METHODS, ROUTER_MODES, ROUTER_PROVIDERS (+2 more)

### Community 3 - "router.ts"
Cohesion: 0.03
Nodes (19): Authentication, CompiledRoute, DEFAULT_ENDPOINTS_FILE, EndpointAuth, Endpoints, EndpointsFile, EnvOption, EventOption (+11 more)

### Community 4 - "mail/schema.gen.ts"
Cohesion: 0.50
Nodes (3): DMARC_POLICIES, MAILER_FIELDS, MAILER_PROVIDERS

### Community 5 - "events/index.ts"
Cohesion: 0.10
Nodes (7): DEFAULT_SOURCE, EventBusOptions, EventMatch, EventTrigger, EVENT_BUS_FIELDS, EVENT_PROVIDERS, EVENT_TRIGGER_FIELDS

### Community 6 - "FunctionRouter"
Cohesion: 0.14
Nodes (5): addCdnDigest(), FunctionRouter, request(), servedByCdn(), trimTrailingSlashes()

### Community 7 - "blob/schema.gen.ts"
Cohesion: 0.20
Nodes (9): BLOB_PROVIDERS, BLOB_STORE_FIELDS, BLOB_STORE_OPERATIONS, BLOB_STORE_WEB_SITE_DEFAULTS, BLOB_STORE_WEB_SITE_FIELDS, CACHE_CONTROL_RULE_FIELDS, CORS_METHODS, CORS_RULE_FIELDS (+1 more)

### Community 8 - "cdn/schema.gen.ts"
Cohesion: 0.29
Nodes (6): CDN_FIELDS, CDN_PROVIDERS, CERT_FIELDS, CERT_PROVIDERS, METHOD_ROUTINGS, PRICE_CLASSES

### Community 10 - "findUp"
Cohesion: 0.40
Nodes (3): findUp(), readEndpoints(), scriptPath()

### Community 13 - "cache/index.ts"
Cohesion: 0.13
Nodes (14): assertCacheName(), Cache, CACHE_ENGINES, CACHE_PROVIDERS, CACHE_SIZES, CacheEngine, CacheOptions, CacheProvider (+6 more)

### Community 17 - "secrets/schema.gen.ts"
Cohesion: 0.33
Nodes (5): SECRET_PROVIDERS, SECRET_REF_FIELDS, SECRET_SERVICES, SECRET_STORE_DEFAULTS, SECRET_STORE_FIELDS

## Knowledge Gaps
- **4 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `FunctionRouter` connect `FunctionRouter` to `findUp`, `router.ts`?**
  _High betweenness centrality (0.122) - this node is a cross-community bridge._
- **Should `router.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.03389830508474576 - nodes in this community are weakly interconnected._
- **Why does `EventBus` connect `EventBus` to `events/index.ts`?**
  _High betweenness centrality (0.044) - this node is a cross-community bridge._
- **Should `events/index.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.09881422924901186 - nodes in this community are weakly interconnected._
- **Why does `addCdnDigest()` connect `FunctionRouter` to `router.ts`?**
  _High betweenness centrality (0.005) - this node is a cross-community bridge._
- **Should `FunctionRouter` be split into smaller, more focused modules?**
  _Cohesion score 0.14285714285714285 - nodes in this community are weakly interconnected._
- **Should `cache/index.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.12987012987012986 - nodes in this community are weakly interconnected._