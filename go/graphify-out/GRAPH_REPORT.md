# Graph Report - go  (2026-12-23)

## Corpus Check
- 92 files · ~60,140 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 1 file(s) not represented in the graph (top: (none) 1)

## Summary
- 843 nodes · 2576 edges · 38 communities (30 shown, 8 thin omitted)
- Extraction: 84% EXTRACTED · 16% INFERRED · 0% AMBIGUOUS · INFERRED: 409 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `248a2612`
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
- go_pkg_testing
- Router
- debug_test.go
- remoteConfig
- cancelOnClose
- RecordType
- DNS
- vercel_test.go
- route53Driver
- .fetchFunctionURL
- sync.Mutex
- dns/conformance_test.go
- blob.go
- .sign
- Cert
- .ListCertificates
- .ListDistributions

## God Nodes (most connected - your core abstractions)
1. `CDN` - 57 edges
2. `must()` - 49 edges
3. `newRouter()` - 47 edges
4. `Table` - 42 edges
5. `DNS` - 34 edges
6. `Cert` - 34 edges
7. `TestDeclarationConformance()` - 24 edges
8. `do()` - 22 edges
9. `Database` - 20 edges
10. `Instance` - 20 edges

## Surprising Connections (you probably didn't know these)
- `functions` --references--> `WithEntryPoint()`  [INFERRED]
  README.md → functions/artifact.go
- `functions` --references--> `JWTAuth()`  [INFERRED]
  README.md → functions/auth.go
- `core` --references--> `JWTAuth()`  [INFERRED]
  README.md → functions/auth.go
- `core` --references--> `Handler`  [INFERRED]
  README.md → functions/router.go
- `table` --references--> `Register()`  [INFERRED]
  README.md → table/table.go

## Import Cycles
- None detected.

## Communities (38 total, 8 thin omitted)

### Community 1 - "declarations_conformance_test.go"
Cohesion: 0.09
Nodes (43): Database, AssertDatabaseName(), AssertRegionID(), joinInts(), New(), WithAllowDestroy(), WithNetwork(), WithPostgres() (+35 more)

### Community 2 - ".fetchPath"
Cohesion: 0.22
Nodes (5): captured, addCDNDigest(), encodeBody(), encodeBodyRaw(), Do()

### Community 3 - "mail.go"
Cohesion: 0.10
Nodes (29): Case, Checked, listOf(), messageOf(), optionsOf(), providerOf(), recipients(), shape() (+21 more)

### Community 4 - "events.go"
Cohesion: 0.14
Nodes (22): Bus, TestConformance(), Driver, DriverFactory, DriverOptions, Event, CheckBusName(), CheckSource() (+14 more)

### Community 5 - "testing.T"
Cohesion: 0.06
Nodes (108): TestACMPrefersIssuedThenNewest(), TestCloudFrontPaginatesAndMapsStatus(), TestEdgeID(), TestGCPBadBodyIsAnError(), TestGCPDrivers(), TestMemoryDriverThroughDNS(), TestNewZoneRules(), TestNormalization() (+100 more)

### Community 6 - "auth_test.go"
Cohesion: 0.12
Nodes (21): inspectToken(), JWTAuth(), call(), newIssuer(), newIssuerWithKid(), TestJWTAuth(), TestJWTAuthAcceptsKidlessTokenWhenJWKSHasOneKey(), TestJWTAuthCustomHeaderTakesBareToken() (+13 more)

### Community 7 - "route53Driver"
Cohesion: 0.20
Nodes (3): fakeRoute53, pagingRoute53, route53API

### Community 8 - "Cache"
Cohesion: 0.12
Nodes (16): Cache, EnvVarFor(), New(), WithEngine(), WithSize(), TestConformance(), Option, SetEnv() (+8 more)

### Community 9 - "context.Context"
Cohesion: 0.11
Nodes (25): table, keyOf(), schemaOf(), TestConformance(), Driver, DriverFactory, DriverOptions, Item (+17 more)

### Community 10 - "CDN"
Cohesion: 0.17
Nodes (14): CDN, createDriver(), escapeBytes(), findUp(), isHex(), objectPath(), readDeployedCDN(), TestObjectPath() (+6 more)

### Community 11 - "dns_test.go"
Cohesion: 0.15
Nodes (5): RegisterDriver(), DriverFactory, TestConcurrentFirstUseOpensOnce(), TestTokenSourceIsReadOnceAndRetriedAfterFailure(), RateLimit

### Community 12 - ".call"
Cohesion: 0.42
Nodes (3): TestGandiDriver(), gandiFormat(), gandiDriver

### Community 14 - "cdn_test.go"
Cohesion: 0.30
Nodes (9): New(), isolate(), newCert(), TestDeployedEndpointsFile(), TestFetchBucketObject(), TestFetchBucketObjectTimeoutCoversHeadersNotBody(), TestResolverBuildsThePathAndQuery(), TestStatusAndURLThroughMemory() (+1 more)

### Community 15 - "blob.Store"
Cohesion: 0.09
Nodes (11): decodeLossy(), encodeComponent(), EnvVarFor(), factoryOf(), invalidPrefixLength(), TestMissingDriverHintOnlyForGCP(), Driver, DriverFactory (+3 more)

### Community 16 - "remote.go"
Cohesion: 0.13
Nodes (6): sharedJWKSCache(), forwardedContext, forwardedRequest, target, targetKind, Client()

### Community 17 - "core.go"
Cohesion: 0.18
Nodes (29): Check, AllOf(), AnyOf(), Authenticated(), Claim(), ClaimEquals(), ClaimMatches(), claims() (+21 more)

### Community 18 - "context.Context"
Cohesion: 0.09
Nodes (7): Client, failingRequester, fakeRequester, newGandiDriver(), newRoute53Driver(), echo(), driver

### Community 19 - "net/http.Request"
Cohesion: 0.24
Nodes (3): serializeRequest(), Result, write()

### Community 20 - "lambda.go"
Cohesion: 0.22
Nodes (9): functionURLEvent, copyHeaders(), eventRequest(), lossyUTF8(), orEmptyObject(), originalRequest(), plainInput(), requestPath() (+1 more)

### Community 22 - "Router"
Cohesion: 0.22
Nodes (8): checkMethod(), Handler, route, RouteOption, invoke(), OnEvent(), WithSchedule(), Schedule

### Community 23 - "debug_test.go"
Cohesion: 0.19
Nodes (10): account, capture(), TestDebugLazyBuildsDataOnlyWhenOn(), TestDebugPrintsNonFiniteNumbersAsNull(), TestDebugWritesRedactedLines(), TestErrorSummary(), TestIsDebug(), TestRedactShapes() (+2 more)

### Community 24 - "remoteConfig"
Cohesion: 0.27
Nodes (3): servedByCDN(), Mode, remoteConfig

### Community 26 - "RecordType"
Cohesion: 0.18
Nodes (11): TestConformanceVercel(), Record, RecordType, vercelDistinct(), vercelFormat(), vercelKey(), vercelRecordName(), vercelRefuseSegments() (+3 more)

### Community 27 - "DNS"
Cohesion: 0.24
Nodes (15): DNS, createDriver(), defaultZone(), New(), RegisterDriver(), WithDriver(), WithManageZone(), WithToken() (+7 more)

### Community 28 - "vercel_test.go"
Cohesion: 0.21
Nodes (11): newVercelDriver(), TestCreateBuildsTheVercelDriver(), TestVercelBoundsTheResponseAndRefusesRedirects(), TestVercelCursorThatDoesNotAdvanceFails(), TestVercelErrorsNameTheCallButNotTheTokenOrQuery(), TestVercelListsWithPageSizeAndFollowsTheCursor(), TestVercelRemoveToleratesAVanishedRecord(), TestVercelTeamScopesCallsByIDThenSlug() (+3 more)

### Community 29 - "route53Driver"
Cohesion: 0.32
Nodes (3): TestRoute53Driver(), TestRoute53FindEscapesWildcardsAndPaginates(), route53Driver

### Community 31 - "sync.Mutex"
Cohesion: 0.22
Nodes (4): limiter, preparation, newLimiter(), serving

### Community 32 - "dns/conformance_test.go"
Cohesion: 0.48
Nodes (5): check(), loadConformance(), TestConformance(), conformanceCase, vercelCase

### Community 33 - "blob.go"
Cohesion: 0.11
Nodes (23): CheckS3BucketName(), New(), NormalizePath(), ParseURI(), Register(), memoryStore(), TestDeclarationsAreChecked(), TestLocationAndURL() (+15 more)

### Community 35 - "Cert"
Cohesion: 0.16
Nodes (16): TestInjectedAndRegisteredDrivers(), TestUnknownProviderDrivers(), Cert, createCertDriver(), NewCert(), RegisterCertDriver(), supported(), WithCertDriver() (+8 more)

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/go`
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 93 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **8 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `CDN` connect `CDN` to `dns/conformance_test.go`, `blob.go`, `.fetchPath`, `Cert`, `testing.T`, `auth_test.go`, `dns_test.go`, `cdn_test.go`, `remote.go`, `go_pkg_testing`, `DNS`, `vercel_test.go`, `sync.Mutex`?**
  _High betweenness centrality (0.073) - this node is a cross-community bridge._
- **Are the 33 inferred relationships involving `must()` (e.g. with `TestConformanceRouterBodyLimit()` and `TestConformanceRouterBodyLimitRateLimited()`) actually correct?**
  _`must()` has 33 INFERRED edges - model-reasoned connections that need verification._
- **What connects `github.com/elaous/cloudgear/go` to the rest of the system?**
  _1 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `declarations_conformance_test.go` be split into smaller, more focused modules?**
  _Cohesion score 0.09411764705882353 - nodes in this community are weakly interconnected._
- **Why does `Table` connect `context.Context` to `mail.go`, `dns_test.go`, `remote.go`, `debug_test.go`, `sync.Mutex`?**
  _High betweenness centrality (0.063) - this node is a cross-community bridge._
- **Should `mail.go` be split into smaller, more focused modules?**
  _Cohesion score 0.10409745293466224 - nodes in this community are weakly interconnected._
- **Why does `DNS` connect `DNS` to `Cert`, `CDN`, `dns_test.go`, `cdn_test.go`, `remote.go`, `RecordType`, `sync.Mutex`?**
  _High betweenness centrality (0.041) - this node is a cross-community bridge._