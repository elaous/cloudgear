# Graph Report - pkg  (2026-12-07)

## Corpus Check
- 81 files · ~51,059 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 1237 nodes · 3961 edges · 44 communities (39 shown, 5 thin omitted)
- Extraction: 82% EXTRACTED · 18% INFERRED · 0% AMBIGUOUS · INFERRED: 722 edges (avg confidence: 0.83)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `6d05e2a3`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- testing.T
- TestDeclarationConformance
- DNS
- mail.go
- events.go
- secrets.go
- Table
- table_test.go
- Cache
- Driver
- context.Context
- auth_test.go
- go_pkg_fmt
- github.com/aws/aws-sdk-go-v2/service/s3.Options
- debug.go
- Router
- cdn_test.go
- core.go
- http.go
- net/http.Request
- github.com/aws/aws-sdk-go-v2/service/secretsmanager.Options
- github.com/aws/aws-sdk-go-v2/service/ssm.Options
- .Describe
- Store
- New
- Cert
- names.go
- .fetchFunctionURL
- lambda.go
- .fetchPath
- blob_test.go
- .LambdaHandler
- blob.go
- .Describe
- createDriver
- CDN
- .ListCertificates
- .ListDistributions
- cron.go
- aws.go
- dns/memory.go
- .sign
- github.com/elaous/cloudgear/pkg

## God Nodes (most connected - your core abstractions)
1. `Router` - 79 edges
2. `CDN` - 71 edges
3. `must()` - 54 edges
4. `newRouter()` - 52 edges
5. `TestDeclarationConformance()` - 44 edges
6. `Table` - 43 edges
7. `Cert` - 34 edges
8. `DNS` - 34 edges
9. `Store` - 21 edges
10. `Database` - 20 edges

## Surprising Connections (you probably didn't know these)
- `declaration options` --references--> `New()`  [INFERRED]
  pkg/README.md → pkg/cache/cache.go
- `core` --references--> `JWTAuth()`  [INFERRED]
  pkg/README.md → pkg/functions/auth.go
- `core` --references--> `Handler`  [INFERRED]
  pkg/README.md → pkg/functions/router.go
- `blob` --references--> `ResetMemory()`  [INFERRED]
  pkg/README.md → pkg/blob/memory.go
- `core` --references--> `Check`  [INFERRED]
  pkg/README.md → pkg/core/core.go

## Import Cycles
- None detected.

## Communities (44 total, 5 thin omitted)

### Community 0 - "testing.T"
Cohesion: 0.06
Nodes (115): TestGCPBadBodyIsAnError(), runRaw(), TestAsyncEventsTolerateOddFieldTypesAndMatchClassification(), TestAsyncFailureReturnsErrorForRetry(), TestAsyncRouteSelection(), TestBusEvent(), TestCronUsesJavaScriptWhitespace(), TestCronValidation() (+107 more)

### Community 1 - "TestDeclarationConformance"
Cohesion: 0.05
Nodes (86): Database, AssertDatabaseName(), AssertRegionID(), joinInts(), New(), WithAllowDestroy(), WithNetwork(), WithPostgres() (+78 more)

### Community 2 - "DNS"
Cohesion: 0.07
Nodes (31): DNS, createDriver(), defaultZone(), RegisterDriver(), TestConcurrentFirstUseOpensOnce(), TestGandiDriver(), TestNewZoneRules(), TestRoute53Driver() (+23 more)

### Community 3 - "mail.go"
Cohesion: 0.07
Nodes (38): Checked, Driver, DriverFactory, DriverOptions, fakeSES, AddressDomain(), contains(), EnvVarFor() (+30 more)

### Community 4 - "events.go"
Cohesion: 0.07
Nodes (36): Bus, Driver, DriverFactory, DriverOptions, Event, NewEventBridgeDriver(), newEventBridgeDriver(), EventBridgeAPI (+28 more)

### Community 5 - "secrets.go"
Cohesion: 0.07
Nodes (40): secrets, Binding, TestConformance(), countingDriver, Driver, DriverFactory, DriverOptions, hydrate() (+32 more)

### Community 6 - "Table"
Cohesion: 0.10
Nodes (25): table, Driver, DriverFactory, dynamoDBDriver, Item, Key, compareKeys(), copyItem() (+17 more)

### Community 7 - "table_test.go"
Cohesion: 0.08
Nodes (24): DriverOptions, NewDynamoDBDriver(), newDynamoDBDriver(), DynamoDBAPI, fakeDynamo, KeyType, Schema, checkAttribute() (+16 more)

### Community 8 - "Cache"
Cohesion: 0.08
Nodes (29): New(), memoryStore(), TestDeclarationsAreChecked(), TestLocationAndURL(), TestPutGetListDeleteUnderAPath(), TestResetKeepsOpenStoresShared(), TestS3Driver(), TestTextDropsAByteOrderMark() (+21 more)

### Community 9 - "Driver"
Cohesion: 0.08
Nodes (10): Client, Driver, DriverOptions, newDriver(), memoryDriver, bytesReader(), isNotFound(), withAccessHint() (+2 more)

### Community 10 - "context.Context"
Cohesion: 0.11
Nodes (9): newCloudFrontDriver(), newGcpDriver(), newGandiDriver(), newRoute53Driver(), isDirectChild(), memoryDriver, notFound(), secretsManagerDriver (+1 more)

### Community 11 - "auth_test.go"
Cohesion: 0.11
Nodes (18): algorithmAllowed(), JWTAuth(), call(), newIssuer(), TestJWTAuth(), TestJWTAuthCustomHeaderTakesBareToken(), TestJWTAuthIgnoresIssuedAtAndAcceptsOnlyCompactTokens(), TestJWTAuthNeedsIssuer() (+10 more)

### Community 12 - "go_pkg_fmt"
Cohesion: 0.13
Nodes (6): EndpointsAPI, servedByCDN(), RateLimit, serving, target, targetKind

### Community 13 - "github.com/aws/aws-sdk-go-v2/service/s3.Options"
Cohesion: 0.15
Nodes (4): fakeS3, NewS3Driver(), newS3Driver(), S3API

### Community 14 - "debug.go"
Cohesion: 0.13
Nodes (21): account, Debug(), DebugLazy(), encode(), ErrorSummary(), finite(), IsDebug(), Redact() (+13 more)

### Community 15 - "Router"
Cohesion: 0.13
Nodes (8): checkMethod(), queryOf(), ForeignHandler, Mode, remoteConfig, route, Router, Schedule

### Community 16 - "cdn_test.go"
Cohesion: 0.18
Nodes (7): objectPathCase, loadConformance(), conformanceCase, Endpoints, endpointsFile, expectError(), fixtureCase

### Community 17 - "core.go"
Cohesion: 0.24
Nodes (24): Check, AllOf(), AnyOf(), Authenticated(), Claim(), ClaimEquals(), ClaimMatches(), claims() (+16 more)

### Community 18 - "http.go"
Cohesion: 0.13
Nodes (19): compiledPath, TestConformancePath(), TestConformanceResult(), Error, EventInfo, Handler, checkRouteMethod(), compilePath() (+11 more)

### Community 20 - "net/http.Request"
Cohesion: 0.18
Nodes (12): gcpEvent(), writable(), errorResult(), marshalJSON(), toResult(), marshal(), limiter, preparation (+4 more)

### Community 21 - "github.com/aws/aws-sdk-go-v2/service/secretsmanager.Options"
Cohesion: 0.15
Nodes (5): fakeManager, TestSecretsManagerDriver(), NewSecretsManagerDriver(), newSecretsManagerDriver(), SecretsManagerAPI

### Community 22 - "github.com/aws/aws-sdk-go-v2/service/ssm.Options"
Cohesion: 0.15
Nodes (5): fakeSSM, TestSSMDriver(), NewSSMDriver(), newSSMDriver(), SSMAPI

### Community 23 - ".Describe"
Cohesion: 0.13
Nodes (11): TestEdgeID(), TestGCPDrivers(), failingRequester, fakeRequester, EdgeID(), truncate(), gcpCDNDriver, gcpCertDriver (+3 more)

### Community 24 - "Store"
Cohesion: 0.12
Nodes (6): encodeComponent(), EnvVarFor(), TestMissingDriverHintOnlyForGCP(), marshal(), NewMemoryDriver(), Store

### Community 25 - "New"
Cohesion: 0.20
Nodes (14): New(), isolate(), newCert(), TestFetchBucketObject(), TestInjectedAndRegisteredDrivers(), TestStatusAndURLThroughMemory(), TestValidation(), Info (+6 more)

### Community 26 - "Cert"
Cohesion: 0.23
Nodes (13): newAcmDriver(), Cert, createCertDriver(), NewCert(), RegisterCertDriver(), supported(), WithCertDriver(), WithCertRegion() (+5 more)

### Community 27 - "names.go"
Cohesion: 0.28
Nodes (14): TestConformance(), New(), TestNormalization(), TestOutsideZoneGetAndRemove(), TestUnknownProvider(), IsWildcardDomain(), IsWithinZone(), jsLower() (+6 more)

### Community 28 - ".fetchFunctionURL"
Cohesion: 0.24
Nodes (12): loadConformance(), TestConformanceGcp(), TestConformanceInput(), TestConformanceRequest(), conformanceFixtures, appendQuery(), buildInput(), parseBody() (+4 more)

### Community 29 - "lambda.go"
Cohesion: 0.22
Nodes (12): forwardedContext, forwardedRequest, functionURLEvent, copyHeaders(), eventRequest(), LambdaRoute(), lossyUTF8(), orEmptyObject() (+4 more)

### Community 30 - ".fetchPath"
Cohesion: 0.29
Nodes (4): addCDNDigest(), encodeBody(), encodeBodyRaw(), FetchOptions

### Community 32 - ".LambdaHandler"
Cohesion: 0.35
Nodes (7): runAsync(), syntheticRequest(), text(), asyncEvent, toLambda(), lambdaConfig, LambdaResponse

### Community 33 - "blob.go"
Cohesion: 0.31
Nodes (9): CheckS3BucketName(), factoryOf(), NormalizePath(), ParseURI(), Register(), expect(), TestConformance(), conformanceCase (+1 more)

### Community 34 - ".Describe"
Cohesion: 0.33
Nodes (4): TestACMPrefersIssuedThenNewest(), TestCloudFrontPaginatesAndMapsStatus(), CertInfo, countingCert

### Community 35 - "createDriver"
Cohesion: 0.22
Nodes (7): createDriver(), findUp(), readDeployedCDN(), TestDeployedEndpointsFile(), TestUnknownProviderDrivers(), Driver, Options

### Community 36 - "CDN"
Cohesion: 0.31
Nodes (9): CDN, escapeBytes(), isHex(), objectPath(), RegisterDriver(), TestObjectPath(), TestConformanceObjectPath(), deployedFile (+1 more)

### Community 37 - ".ListCertificates"
Cohesion: 0.39
Nodes (3): acmAPI, acmDriver, fakeACM

### Community 38 - ".ListDistributions"
Cohesion: 0.39
Nodes (3): cloudFrontAPI, cloudFrontDriver, fakeCloudFront

### Community 39 - "cron.go"
Cohesion: 0.39
Nodes (4): cronValue(), NormalizeCron(), parseCronField(), cronField

### Community 42 - ".sign"
Cohesion: 0.40
Nodes (3): TestConformanceRegion(), firstNonEmpty(), regionFromURL()

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/pkg`
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 83 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **5 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Router` connect `Router` to `testing.T`, `.LambdaHandler`, `createDriver`, `CDN`, `.sign`, `auth_test.go`, `go_pkg_fmt`, `cdn_test.go`, `core.go`, `http.go`, `go_pkg_strings`, `net/http.Request`, `.fetchFunctionURL`, `lambda.go`, `.fetchPath`, `blob_test.go`?**
  _High betweenness centrality (0.083) - this node is a cross-community bridge._
- **Are the 41 inferred relationships involving `must()` (e.g. with `TestAsyncEventsTolerateOddFieldTypesAndMatchClassification()` and `TestAsyncFailureReturnsErrorForRetry()`) actually correct?**
  _`must()` has 41 INFERRED edges - model-reasoned connections that need verification._
- **What connects `github.com/elaous/cloudgear/pkg` to the rest of the system?**
  _1 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `testing.T` be split into smaller, more focused modules?**
  _Cohesion score 0.05935483870967742 - nodes in this community are weakly interconnected._
- **Why does `CDN` connect `CDN` to `testing.T`, `DNS`, `auth_test.go`, `go_pkg_fmt`, `debug.go`, `Router`, `cdn_test.go`, `http.go`, `go_pkg_strings`, `New`, `Cert`, `names.go`, `lambda.go`, `.fetchPath`, `blob_test.go`, `blob.go`, `createDriver`, `cron.go`, `dns/memory.go`?**
  _High betweenness centrality (0.061) - this node is a cross-community bridge._
- **Should `TestDeclarationConformance` be split into smaller, more focused modules?**
  _Cohesion score 0.05493221131369799 - nodes in this community are weakly interconnected._
- **Why does `Table` connect `Table` to `TestDeclarationConformance`, `table_test.go`, `go_pkg_fmt`, `debug.go`, `cdn_test.go`, `go_pkg_strings`?**
  _High betweenness centrality (0.060) - this node is a cross-community bridge._