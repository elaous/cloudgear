# Graph Report - packages  (2026-12-07)

## Corpus Check
- 81 files · ~24,048 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 61 nodes · 50 edges · 11 communities (8 shown, 3 thin omitted)
- Extraction: 100% EXTRACTED · 0% INFERRED · 0% AMBIGUOUS
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `8229b067`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- dns/schema.gen.ts
- table/schema.gen.ts
- functions/schema.gen.ts
- mail/schema.gen.ts
- events/schema.gen.ts
- blob/schema.gen.ts
- cdn/schema.gen.ts
- cache/schema.gen.ts
- secrets/schema.gen.ts
- iam/schema.gen.ts
- network/schema.gen.ts

## God Nodes (most connected - your core abstractions)
1. `BLOB_PROVIDERS` - 1 edges
2. `CORS_METHODS` - 1 edges
3. `BLOB_STORE_FIELDS` - 1 edges
4. `BLOB_STORE_OPERATIONS` - 1 edges
5. `CORS_RULE_FIELDS` - 1 edges
6. `CACHE_CONTROL_RULE_FIELDS` - 1 edges
7. `SITE_FILES_FIELDS` - 1 edges
8. `BLOB_STORE_WEB_SITE_FIELDS` - 1 edges
9. `BLOB_STORE_WEB_SITE_DEFAULTS` - 1 edges
10. `CACHE_PROVIDERS` - 1 edges

## Surprising Connections (you probably didn't know these)
- None detected - all connections are within the same source files.

## Import Cycles
- None detected.

## Communities (11 total, 3 thin omitted)

### Community 1 - "table/schema.gen.ts"
Cohesion: 0.40
Nodes (4): TABLE_DEFAULTS, TABLE_FIELDS, TABLE_KEY_TYPES, TABLE_PROVIDERS

### Community 2 - "functions/schema.gen.ts"
Cohesion: 0.18
Nodes (10): ACCESS_FIELDS, AUTHENTICATIONS, FUNCTION_ROUTER_FIELDS, FUNCTION_ROUTER_ROUTE_FIELDS, RESPONSE_KINDS, ROUTE_METHODS, ROUTER_MODES, ROUTER_PROVIDERS (+2 more)

### Community 4 - "mail/schema.gen.ts"
Cohesion: 0.50
Nodes (3): DMARC_POLICIES, MAILER_FIELDS, MAILER_PROVIDERS

### Community 5 - "events/schema.gen.ts"
Cohesion: 0.50
Nodes (3): EVENT_BUS_FIELDS, EVENT_PROVIDERS, EVENT_TRIGGER_FIELDS

### Community 7 - "blob/schema.gen.ts"
Cohesion: 0.20
Nodes (9): BLOB_PROVIDERS, BLOB_STORE_FIELDS, BLOB_STORE_OPERATIONS, BLOB_STORE_WEB_SITE_DEFAULTS, BLOB_STORE_WEB_SITE_FIELDS, CACHE_CONTROL_RULE_FIELDS, CORS_METHODS, CORS_RULE_FIELDS (+1 more)

### Community 8 - "cdn/schema.gen.ts"
Cohesion: 0.29
Nodes (6): CDN_FIELDS, CDN_PROVIDERS, CERT_FIELDS, CERT_PROVIDERS, METHOD_ROUTINGS, PRICE_CLASSES

### Community 13 - "cache/schema.gen.ts"
Cohesion: 0.33
Nodes (5): CACHE_DEFAULTS, CACHE_ENGINES, CACHE_FIELDS, CACHE_PROVIDERS, CACHE_SIZES

### Community 17 - "secrets/schema.gen.ts"
Cohesion: 0.33
Nodes (5): SECRET_PROVIDERS, SECRET_REF_FIELDS, SECRET_SERVICES, SECRET_STORE_DEFAULTS, SECRET_STORE_FIELDS

## Knowledge Gaps
- **3 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Not enough signal to generate questions. This usually means the corpus has no AMBIGUOUS edges, no bridge nodes, no INFERRED relationships, and all communities are tightly cohesive. Add more files or run with --mode deep to extract richer edges._