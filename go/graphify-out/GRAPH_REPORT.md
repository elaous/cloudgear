# Graph Report - go  (2026-12-12)

## Corpus Check
- 89 files · ~53,830 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 471 nodes · 1213 edges · 14 communities (10 shown, 4 thin omitted)
- Extraction: 88% EXTRACTED · 12% INFERRED · 0% AMBIGUOUS · INFERRED: 142 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `eba73034`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- github.com/elaous/cloudgear/go
- declarations_conformance_test.go
- Router
- mail.go
- events.go
- Cache
- context.Context
- fakeS3
- testing.T
- core.go
- blob.go
- CDN
- .ListCertificates
- .ListDistributions

## God Nodes (most connected - your core abstractions)
1. `Table` - 42 edges
2. `Router` - 41 edges
3. `CDN` - 41 edges
4. `Cert` - 29 edges
5. `TestDeclarationConformance()` - 24 edges
6. `Database` - 20 edges
7. `Instance` - 20 edges
8. `Cache` - 19 edges
9. `artifact` - 16 edges
10. `New()` - 15 edges

## Surprising Connections (you probably didn't know these)
- `declaration options` --references--> `New()`  [INFERRED]
  README.md → cache/cache.go
- `core` --references--> `Handler`  [INFERRED]
  README.md → functions/router.go
- `functions` --references--> `Public()`  [INFERRED]
  README.md → functions/router.go
- `mail` --references--> `Register()`  [INFERRED]
  README.md → mail/mail.go
- `mail` --references--> `WithFrom()`  [INFERRED]
  README.md → mail/mail.go

## Import Cycles
- None detected.

## Communities (14 total, 4 thin omitted)

### Community 1 - "declarations_conformance_test.go"
Cohesion: 0.10
Nodes (42): Database, AssertDatabaseName(), AssertRegionID(), joinInts(), New(), WithAllowDestroy(), WithNetwork(), WithPostgres() (+34 more)

### Community 2 - "Router"
Cohesion: 0.08
Nodes (27): artifact, TestWithArtifactIsChecked(), WithArchitecture(), WithArtifact(), WithEntryPoint(), WithFunctionName(), WithRuntime(), ArtifactOption (+19 more)

### Community 3 - "mail.go"
Cohesion: 0.12
Nodes (28): Checked, listOf(), messageOf(), optionsOf(), providerOf(), recipients(), shape(), TestConformance() (+20 more)

### Community 4 - "events.go"
Cohesion: 0.12
Nodes (23): Bus, TestConformance(), Driver, DriverFactory, DriverOptions, Event, CheckBusName(), CheckSource() (+15 more)

### Community 8 - "Cache"
Cohesion: 0.11
Nodes (16): Cache, EnvVarFor(), New(), WithEngine(), WithSize(), TestConformance(), Option, blob (+8 more)

### Community 9 - "context.Context"
Cohesion: 0.07
Nodes (28): failingRequester, fakeRequester, driver, table, keyOf(), schemaOf(), TestConformance(), Driver (+20 more)

### Community 14 - "testing.T"
Cohesion: 0.07
Nodes (28): isolate(), newCert(), TestACMPrefersIssuedThenNewest(), TestCloudFrontPaginatesAndMapsStatus(), TestDeployedEndpointsFile(), TestEdgeID(), TestFetchBucketObject(), TestGCPBadBodyIsAnError() (+20 more)

### Community 17 - "core.go"
Cohesion: 0.26
Nodes (22): Check, AllOf(), AnyOf(), Authenticated(), Claim(), ClaimEquals(), ClaimMatches(), claims() (+14 more)

### Community 33 - "blob.go"
Cohesion: 0.07
Nodes (26): CheckS3BucketName(), encodeComponent(), EnvVarFor(), factoryOf(), New(), NormalizePath(), ParseURI(), Register() (+18 more)

### Community 35 - "CDN"
Cohesion: 0.09
Nodes (30): CDN, createDriver(), escapeBytes(), findUp(), isHex(), New(), objectPath(), readDeployedCDN() (+22 more)

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/go`
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 61 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **4 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Router` connect `Router` to `blob.go`, `declarations_conformance_test.go`, `CDN`, `Cache`, `testing.T`, `core.go`?**
  _High betweenness centrality (0.133) - this node is a cross-community bridge._
- **What connects `github.com/elaous/cloudgear/go` to the rest of the system?**
  _1 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `declarations_conformance_test.go` be split into smaller, more focused modules?**
  _Cohesion score 0.09647058823529411 - nodes in this community are weakly interconnected._
- **Why does `Table` connect `context.Context` to `blob.go`, `declarations_conformance_test.go`, `events.go`, `Cache`, `testing.T`?**
  _High betweenness centrality (0.122) - this node is a cross-community bridge._
- **Should `Router` be split into smaller, more focused modules?**
  _Cohesion score 0.08456659619450317 - nodes in this community are weakly interconnected._
- **Why does `CDN` connect `CDN` to `blob.go`, `Router`, `declarations_conformance_test.go`, `events.go`, `Cache`, `context.Context`, `testing.T`?**
  _High betweenness centrality (0.091) - this node is a cross-community bridge._
- **Should `mail.go` be split into smaller, more focused modules?**
  _Cohesion score 0.12375533428165007 - nodes in this community are weakly interconnected._