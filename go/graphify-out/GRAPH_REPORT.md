# Graph Report - go  (2026-12-13)

## Corpus Check
- 89 files · ~56,004 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 1 file(s) not represented in the graph (top: (none) 1)

## Summary
- 698 nodes · 2001 edges · 21 communities (17 shown, 4 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 285 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `e0047ed1`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- github.com/elaous/cloudgear/go
- declarations_conformance_test.go
- Router
- mail.go
- events.go
- testing.T
- auth_test.go
- route53Driver
- Cache
- context.Context
- CDN
- dns_test.go
- .call
- fakeS3
- cdn_test.go
- TestInjectedAndRegisteredDrivers
- core.go
- blob.go
- Cert
- .ListCertificates
- .ListDistributions

## God Nodes (most connected - your core abstractions)
1. `Router` - 67 edges
2. `CDN` - 52 edges
3. `Table` - 42 edges
4. `Cert` - 31 edges
5. `newRouter()` - 27 edges
6. `TestDeclarationConformance()` - 24 edges
7. `Store` - 23 edges
8. `must()` - 22 edges
9. `do()` - 20 edges
10. `Database` - 20 edges

## Surprising Connections (you probably didn't know these)
- `functions` --references--> `WithEntryPoint()`  [INFERRED]
  README.md → functions/artifact.go
- `core` --references--> `JWTAuth()`  [INFERRED]
  README.md → functions/auth.go
- `functions` --references--> `JWTAuth()`  [INFERRED]
  README.md → functions/auth.go
- `functions` --references--> `Public()`  [INFERRED]
  README.md → functions/router.go
- `functions` --references--> `WithEndpoints()`  [INFERRED]
  README.md → functions/remote.go

## Import Cycles
- None detected.

## Communities (21 total, 4 thin omitted)

### Community 1 - "declarations_conformance_test.go"
Cohesion: 0.09
Nodes (42): Database, AssertDatabaseName(), AssertRegionID(), joinInts(), New(), WithAllowDestroy(), WithNetwork(), WithPostgres() (+34 more)

### Community 2 - "Router"
Cohesion: 0.06
Nodes (26): addCDNDigest(), appendQuery(), checkMethod(), encodeBody(), encodeBodyRaw(), queryOf(), servedByCDN(), WithCert() (+18 more)

### Community 3 - "mail.go"
Cohesion: 0.11
Nodes (28): Checked, listOf(), messageOf(), optionsOf(), providerOf(), recipients(), shape(), TestConformance() (+20 more)

### Community 4 - "events.go"
Cohesion: 0.13
Nodes (22): Bus, TestConformance(), Driver, DriverFactory, DriverOptions, Event, CheckBusName(), CheckSource() (+14 more)

### Community 5 - "testing.T"
Cohesion: 0.09
Nodes (55): account, capture(), TestDebugLazyBuildsDataOnlyWhenOn(), TestDebugPrintsNonFiniteNumbersAsNull(), TestDebugWritesRedactedLines(), TestErrorSummary(), TestIsDebug(), TestRedactShapes() (+47 more)

### Community 6 - "auth_test.go"
Cohesion: 0.08
Nodes (26): inspectToken(), JWTAuth(), sharedJWKSCache(), call(), newIssuer(), newIssuerWithKid(), TestJWTAuth(), TestJWTAuthAcceptsKidlessTokenWhenJWKSHasOneKey() (+18 more)

### Community 7 - "route53Driver"
Cohesion: 0.13
Nodes (6): TestRoute53Driver(), TestRoute53FindEscapesWildcardsAndPaginates(), fakeRoute53, pagingRoute53, route53API, route53Driver

### Community 8 - "Cache"
Cohesion: 0.07
Nodes (28): Cache, EnvVarFor(), New(), WithEngine(), WithSize(), TestConformance(), Option, Case (+20 more)

### Community 9 - "context.Context"
Cohesion: 0.06
Nodes (29): failingRequester, fakeRequester, echo(), driver, table, keyOf(), schemaOf(), TestConformance() (+21 more)

### Community 10 - "CDN"
Cohesion: 0.17
Nodes (15): CDN, createDriver(), escapeBytes(), findUp(), isHex(), objectPath(), readDeployedCDN(), TestDeployedEndpointsFile() (+7 more)

### Community 11 - "dns_test.go"
Cohesion: 0.14
Nodes (6): TestMemoryDriverThroughDNS(), TestNewZoneRules(), TestNormalization(), TestOutsideZoneGetAndRemove(), TestUnknownProvider(), newRoute53Driver()

### Community 12 - ".call"
Cohesion: 0.42
Nodes (3): TestGandiDriver(), gandiFormat(), gandiDriver

### Community 14 - "cdn_test.go"
Cohesion: 0.19
Nodes (11): New(), isolate(), newCert(), TestACMPrefersIssuedThenNewest(), TestCloudFrontPaginatesAndMapsStatus(), TestEdgeID(), TestFetchBucketObject(), TestGCPBadBodyIsAnError() (+3 more)

### Community 15 - "TestInjectedAndRegisteredDrivers"
Cohesion: 0.40
Nodes (5): RegisterDriver(), TestInjectedAndRegisteredDrivers(), DriverFactory, TestConcurrentFirstUseOpensOnce(), TestTokenSourceIsReadOnceAndRetriedAfterFailure()

### Community 17 - "core.go"
Cohesion: 0.17
Nodes (30): Check, AllOf(), AnyOf(), Authenticated(), Claim(), ClaimEquals(), ClaimMatches(), claims() (+22 more)

### Community 33 - "blob.go"
Cohesion: 0.05
Nodes (36): CheckS3BucketName(), decodeLossy(), encodeComponent(), EnvVarFor(), factoryOf(), invalidPrefixLength(), New(), NormalizePath() (+28 more)

### Community 35 - "Cert"
Cohesion: 0.18
Nodes (14): Cert, createCertDriver(), NewCert(), RegisterCertDriver(), supported(), WithCertDriver(), WithCertRegion(), CertDriver (+6 more)

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/go`
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 84 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **4 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Router` connect `Router` to `blob.go`, `declarations_conformance_test.go`, `events.go`, `testing.T`, `auth_test.go`, `Cache`, `context.Context`, `CDN`, `cdn_test.go`, `core.go`?**
  _High betweenness centrality (0.149) - this node is a cross-community bridge._
- **What connects `github.com/elaous/cloudgear/go` to the rest of the system?**
  _1 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `declarations_conformance_test.go` be split into smaller, more focused modules?**
  _Cohesion score 0.0942684766214178 - nodes in this community are weakly interconnected._
- **Why does `CDN` connect `CDN` to `blob.go`, `Router`, `Cert`, `events.go`, `testing.T`, `auth_test.go`, `declarations_conformance_test.go`, `Cache`, `context.Context`, `dns_test.go`, `cdn_test.go`, `TestInjectedAndRegisteredDrivers`, `core.go`?**
  _High betweenness centrality (0.081) - this node is a cross-community bridge._
- **Should `Router` be split into smaller, more focused modules?**
  _Cohesion score 0.06140350877192982 - nodes in this community are weakly interconnected._
- **Why does `Table` connect `context.Context` to `blob.go`, `declarations_conformance_test.go`, `mail.go`, `events.go`, `auth_test.go`, `Cache`, `dns_test.go`?**
  _High betweenness centrality (0.078) - this node is a cross-community bridge._
- **Should `mail.go` be split into smaller, more focused modules?**
  _Cohesion score 0.1141025641025641 - nodes in this community are weakly interconnected._