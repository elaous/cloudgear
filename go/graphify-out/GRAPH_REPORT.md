# Graph Report - go  (2026-12-07)

## Corpus Check
- 81 files · ~51,071 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 289 nodes · 689 edges · 12 communities (8 shown, 4 thin omitted)
- Extraction: 90% EXTRACTED · 10% INFERRED · 0% AMBIGUOUS · INFERRED: 66 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `8229b067`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- github.com/elaous/cloudgear/go
- declarations_conformance_test.go
- cloudgear Go libraries
- context.Context
- fakeS3
- testing.T
- core.go
- Cert
- blob.go
- CDN
- .ListCertificates
- .ListDistributions

## God Nodes (most connected - your core abstractions)
1. `CDN` - 38 edges
2. `Cert` - 29 edges
3. `TestDeclarationConformance()` - 24 edges
4. `Store` - 22 edges
5. `Database` - 20 edges
6. `Instance` - 20 edges
7. `New()` - 15 edges
8. `cloudgear Go libraries` - 14 edges
9. `Check` - 12 edges
10. `Driver` - 10 edges

## Surprising Connections (you probably didn't know these)
- `dns` --references--> `WithDriver()`  [INFERRED]
  README.md → blob/blob.go
- `core` --references--> `Check`  [INFERRED]
  README.md → core/core.go
- `core` --references--> `Authenticated()`  [INFERRED]
  README.md → core/core.go
- `core` --references--> `Claim()`  [INFERRED]
  README.md → core/core.go
- `core` --references--> `ClaimEquals()`  [INFERRED]
  README.md → core/core.go

## Import Cycles
- None detected.

## Communities (12 total, 4 thin omitted)

### Community 1 - "declarations_conformance_test.go"
Cohesion: 0.09
Nodes (42): Database, AssertDatabaseName(), AssertRegionID(), joinInts(), New(), WithAllowDestroy(), WithNetwork(), WithPostgres() (+34 more)

### Community 8 - "cloudgear Go libraries"
Cohesion: 0.17
Nodes (11): blob, cache, cdn, cloudgear Go libraries, debug, declaration options, events, functions (+3 more)

### Community 9 - "context.Context"
Cohesion: 0.10
Nodes (8): TestMissingDriverHintOnlyForGCP(), Driver, DriverOptions, newDriver(), Store, failingRequester, fakeRequester, driver

### Community 14 - "testing.T"
Cohesion: 0.08
Nodes (25): memoryStore(), TestDeclarationsAreChecked(), TestLocationAndURL(), TestPutGetListDeleteUnderAPath(), TestResetKeepsOpenStoresShared(), TestS3Driver(), TestTextDropsAByteOrderMark(), WithDriver() (+17 more)

### Community 17 - "core.go"
Cohesion: 0.26
Nodes (21): Check, AllOf(), AnyOf(), Authenticated(), Claim(), ClaimEquals(), ClaimMatches(), claims() (+13 more)

### Community 26 - "Cert"
Cohesion: 0.15
Nodes (22): New(), New(), isolate(), newCert(), TestFetchBucketObject(), TestInjectedAndRegisteredDrivers(), TestStatusAndURLThroughMemory(), TestValidation() (+14 more)

### Community 33 - "blob.go"
Cohesion: 0.10
Nodes (12): CheckS3BucketName(), encodeComponent(), EnvVarFor(), factoryOf(), NormalizePath(), ParseURI(), Register(), WithRegion() (+4 more)

### Community 35 - "CDN"
Cohesion: 0.10
Nodes (17): CDN, createDriver(), escapeBytes(), findUp(), isHex(), objectPath(), readDeployedCDN(), RegisterDriver() (+9 more)

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/go`
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 49 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **4 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `CDN` connect `CDN` to `blob.go`, `declarations_conformance_test.go`, `context.Context`, `testing.T`, `Cert`?**
  _High betweenness centrality (0.144) - this node is a cross-community bridge._
- **What connects `github.com/elaous/cloudgear/go` to the rest of the system?**
  _1 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `declarations_conformance_test.go` be split into smaller, more focused modules?**
  _Cohesion score 0.08821548821548822 - nodes in this community are weakly interconnected._
- **Why does `Cert` connect `Cert` to `blob.go`, `CDN`, `declarations_conformance_test.go`, `context.Context`?**
  _High betweenness centrality (0.090) - this node is a cross-community bridge._
- **Should `context.Context` be split into smaller, more focused modules?**
  _Cohesion score 0.1 - nodes in this community are weakly interconnected._
- **Why does `Store` connect `context.Context` to `blob.go`, `Cert`, `CDN`, `testing.T`?**
  _High betweenness centrality (0.083) - this node is a cross-community bridge._
- **Should `testing.T` be split into smaller, more focused modules?**
  _Cohesion score 0.07928118393234672 - nodes in this community are weakly interconnected._