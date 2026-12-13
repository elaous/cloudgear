# Graph Report - go  (2026-12-13)

## Corpus Check
- 90 files · ~57,637 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 1 file(s) not represented in the graph (top: (none) 1)

## Summary
- 776 nodes · 2337 edges · 30 communities (25 shown, 5 thin omitted)
- Extraction: 84% EXTRACTED · 16% INFERRED · 0% AMBIGUOUS · INFERRED: 374 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `f3db3661`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- github.com/elaous/cloudgear/go
- declarations_conformance_test.go
- .fetchPath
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
- blob.Store
- remote.go
- core.go
- context.Context
- net/http.Request
- lambda.go
- go_pkg_fmt
- Router
- debug_test.go
- remoteConfig
- cancelOnClose
- blob.go
- Cert
- .ListCertificates
- .ListDistributions

## God Nodes (most connected - your core abstractions)
1. `Router` - 75 edges
2. `CDN` - 53 edges
3. `must()` - 49 edges
4. `newRouter()` - 47 edges
5. `Table` - 42 edges
6. `Cert` - 31 edges
7. `TestDeclarationConformance()` - 24 edges
8. `do()` - 22 edges
9. `RateLimit` - 20 edges
10. `Database` - 20 edges

## Surprising Connections (you probably didn't know these)
- `core` --references--> `Handler`  [INFERRED]
  README.md → functions/router.go
- `functions` --references--> `WithEntryPoint()`  [INFERRED]
  README.md → functions/artifact.go
- `functions` --references--> `JWTAuth()`  [INFERRED]
  README.md → functions/auth.go
- `core` --references--> `JWTAuth()`  [INFERRED]
  README.md → functions/auth.go
- `functions` --references--> `TrustContext()`  [INFERRED]
  README.md → functions/lambda.go

## Import Cycles
- None detected.

## Communities (30 total, 5 thin omitted)

### Community 1 - "declarations_conformance_test.go"
Cohesion: 0.09
Nodes (43): Database, AssertDatabaseName(), AssertRegionID(), joinInts(), New(), WithAllowDestroy(), WithNetwork(), WithPostgres() (+35 more)

### Community 2 - ".fetchPath"
Cohesion: 0.16
Nodes (7): addCDNDigest(), appendQuery(), encodeBody(), encodeBodyRaw(), queryOf(), FetchOptions, Do()

### Community 3 - "mail.go"
Cohesion: 0.11
Nodes (29): Case, Checked, listOf(), messageOf(), optionsOf(), providerOf(), recipients(), shape() (+21 more)

### Community 4 - "events.go"
Cohesion: 0.14
Nodes (22): Bus, TestConformance(), Driver, DriverFactory, DriverOptions, Event, CheckBusName(), CheckSource() (+14 more)

### Community 5 - "testing.T"
Cohesion: 0.06
Nodes (101): TestACMPrefersIssuedThenNewest(), TestCloudFrontPaginatesAndMapsStatus(), TestEdgeID(), TestGCPBadBodyIsAnError(), TestGCPDrivers(), captured, bodyLimitRequest(), intPointer() (+93 more)

### Community 6 - "auth_test.go"
Cohesion: 0.12
Nodes (21): inspectToken(), JWTAuth(), call(), newIssuer(), newIssuerWithKid(), TestJWTAuth(), TestJWTAuthAcceptsKidlessTokenWhenJWKSHasOneKey(), TestJWTAuthCustomHeaderTakesBareToken() (+13 more)

### Community 7 - "route53Driver"
Cohesion: 0.13
Nodes (6): TestRoute53Driver(), TestRoute53FindEscapesWildcardsAndPaginates(), fakeRoute53, pagingRoute53, route53API, route53Driver

### Community 8 - "Cache"
Cohesion: 0.12
Nodes (16): Cache, EnvVarFor(), New(), WithEngine(), WithSize(), TestConformance(), Option, blob (+8 more)

### Community 9 - "context.Context"
Cohesion: 0.10
Nodes (26): SetEnv(), table, keyOf(), schemaOf(), TestConformance(), Driver, DriverFactory, DriverOptions (+18 more)

### Community 10 - "CDN"
Cohesion: 0.21
Nodes (13): CDN, createDriver(), escapeBytes(), findUp(), isHex(), objectPath(), readDeployedCDN(), TestObjectPath() (+5 more)

### Community 11 - "dns_test.go"
Cohesion: 0.10
Nodes (11): RegisterDriver(), DriverFactory, TestConcurrentFirstUseOpensOnce(), TestMemoryDriverThroughDNS(), TestNewZoneRules(), TestNormalization(), TestOutsideZoneGetAndRemove(), TestTokenSourceIsReadOnceAndRetriedAfterFailure() (+3 more)

### Community 12 - ".call"
Cohesion: 0.42
Nodes (3): TestGandiDriver(), gandiFormat(), gandiDriver

### Community 14 - "cdn_test.go"
Cohesion: 0.29
Nodes (9): New(), isolate(), newCert(), TestDeployedEndpointsFile(), TestFetchBucketObject(), TestFetchBucketObjectTimeoutCoversHeadersNotBody(), TestInjectedAndRegisteredDrivers(), TestStatusAndURLThroughMemory() (+1 more)

### Community 15 - "blob.Store"
Cohesion: 0.06
Nodes (12): decodeLossy(), encodeComponent(), EnvVarFor(), factoryOf(), invalidPrefixLength(), TestMissingDriverHintOnlyForGCP(), Client, Driver (+4 more)

### Community 16 - "remote.go"
Cohesion: 0.14
Nodes (5): sharedJWKSCache(), serving, target, targetKind, Client()

### Community 17 - "core.go"
Cohesion: 0.18
Nodes (29): Check, AllOf(), AnyOf(), Authenticated(), Claim(), ClaimEquals(), ClaimMatches(), claims() (+21 more)

### Community 18 - "context.Context"
Cohesion: 0.11
Nodes (7): failingRequester, fakeRequester, newGandiDriver(), newRoute53Driver(), firstNonEmpty(), regionFromURL(), echo()

### Community 19 - "net/http.Request"
Cohesion: 0.18
Nodes (5): limiter, serializeRequest(), Result, invoke(), write()

### Community 20 - "lambda.go"
Cohesion: 0.18
Nodes (15): forwardedContext, forwardedRequest, functionURLEvent, copyHeaders(), eventRequest(), LambdaRoute(), lossyUTF8(), orEmptyObject() (+7 more)

### Community 21 - "go_pkg_fmt"
Cohesion: 0.18
Nodes (5): expect(), TestConformanceGetText(), conformanceCase, Expand(), expandPlaceholder()

### Community 22 - "Router"
Cohesion: 0.23
Nodes (8): checkMethod(), Handler, route, RouteOption, Router, OnEvent(), WithSchedule(), Schedule

### Community 23 - "debug_test.go"
Cohesion: 0.19
Nodes (10): account, capture(), TestDebugLazyBuildsDataOnlyWhenOn(), TestDebugPrintsNonFiniteNumbersAsNull(), TestDebugWritesRedactedLines(), TestErrorSummary(), TestIsDebug(), TestRedactShapes() (+2 more)

### Community 24 - "remoteConfig"
Cohesion: 0.27
Nodes (3): servedByCDN(), Mode, remoteConfig

### Community 33 - "blob.go"
Cohesion: 0.12
Nodes (20): CheckS3BucketName(), New(), NormalizePath(), ParseURI(), Register(), memoryStore(), TestDeclarationsAreChecked(), TestLocationAndURL() (+12 more)

### Community 35 - "Cert"
Cohesion: 0.16
Nodes (15): TestUnknownProviderDrivers(), Cert, createCertDriver(), NewCert(), RegisterCertDriver(), supported(), WithCertDriver(), WithCertRegion() (+7 more)

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/go`
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 90 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **5 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Router` connect `Router` to `blob.go`, `.fetchPath`, `testing.T`, `auth_test.go`, `CDN`, `dns_test.go`, `cdn_test.go`, `remote.go`, `core.go`, `context.Context`, `net/http.Request`, `lambda.go`, `go_pkg_fmt`, `remoteConfig`?**
  _High betweenness centrality (0.149) - this node is a cross-community bridge._
- **Are the 33 inferred relationships involving `must()` (e.g. with `TestConformanceRouterBodyLimit()` and `TestConformanceRouterBodyLimitRateLimited()`) actually correct?**
  _`must()` has 33 INFERRED edges - model-reasoned connections that need verification._
- **What connects `github.com/elaous/cloudgear/go` to the rest of the system?**
  _1 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `declarations_conformance_test.go` be split into smaller, more focused modules?**
  _Cohesion score 0.09125188536953242 - nodes in this community are weakly interconnected._
- **Why does `CDN` connect `CDN` to `blob.go`, `.fetchPath`, `Cert`, `testing.T`, `auth_test.go`, `dns_test.go`, `cdn_test.go`, `remote.go`, `lambda.go`, `go_pkg_fmt`, `Router`?**
  _High betweenness centrality (0.075) - this node is a cross-community bridge._
- **Should `mail.go` be split into smaller, more focused modules?**
  _Cohesion score 0.10801393728222997 - nodes in this community are weakly interconnected._
- **Why does `Table` connect `context.Context` to `blob.go`, `declarations_conformance_test.go`, `dns_test.go`, `remote.go`, `go_pkg_fmt`, `debug_test.go`?**
  _High betweenness centrality (0.069) - this node is a cross-community bridge._