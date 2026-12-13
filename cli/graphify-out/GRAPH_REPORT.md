# Graph Report - cli  (2026-12-13)

## Corpus Check
- 311 files · ~303,978 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 8 file(s) not represented in the graph (top: .cdn 2, .prototxt 2, .warnings 2)

## Summary
- 1613 nodes · 5365 edges · 54 communities (40 shown, 14 thin omitted)
- Extraction: 81% EXTRACTED · 19% INFERRED · 0% AMBIGUOUS · INFERRED: 1032 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `f3db3661`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- edge.go
- Node
- testing.T
- File
- functionDriver
- gobuild_test.go
- Root
- Open
- github.com/elaous/cloudgear/cli/internal/analyze/tsfront.Node
- main.go
- site/validate.go
- Model
- apply.go
- node.go
- go_pkg_strings
- tomlReader
- Binding
- s3_test.go
- network.go
- Binding
- Project
- github.com/elaous/cloudgear/cli
- secrets_test.go
- Node
- sitesync.go
- bundles_test.go
- golang_test.go
- github.com/aws/aws-sdk-go-v2/service/lambda.Options
- index_test.go
- route53.go
- .call
- DesiredEntries
- Result
- policy.go
- Schedule
- testing.T
- .analyzeEdge
- functions.go
- limited
- Unsupported
- bundles_test.go
- github.com/elaous/cloudgear/cli/internal/jsonx.Value
- fakeDNS
- frontend.go
- blob.go
- desired.go
- generate.go
- main_test.go
- cron.go

## God Nodes (most connected - your core abstractions)
1. `Node` - 97 edges
2. `Analyzer` - 63 edges
3. `fakeCloud` - 60 edges
4. `Project` - 58 edges
5. `walker` - 51 edges
6. `File` - 42 edges
7. `walker` - 42 edges
8. `analyzePython()` - 37 edges
9. `analyzeGo()` - 35 edges
10. `goProject()` - 35 edges

## Surprising Connections (you probably didn't know these)
- `InBatches()` --calls--> `run()`  [INFERRED]
  internal/drivers/sitesync/sitesync.go → cmd/cloudgear/main.go
- `TestEnvFileGuard()` --calls--> `run()`  [INFERRED]
  internal/secrets/secrets_test.go → cmd/cloudgear/main.go
- `retried()` --calls--> `run()`  [INFERRED]
  internal/drivers/gcp/functions.go → cmd/cloudgear/main.go
- `frontendFor()` --references--> `Frontend`  [EXTRACTED]
  cmd/cloudgear/main.go → internal/analyze/frontend.go
- `parse()` --calls--> `value`  [INFERRED]
  cmd/cloudgear/main.go → internal/analyze/pyfront/fold.go

## Import Cycles
- None detected.

## Communities (54 total, 14 thin omitted)

### Community 0 - "edge.go"
Cohesion: 0.10
Nodes (30): API, CDN, CDNDecl, CertDecl, Certificate, DNSDecl, edgeValidator, Mailer (+22 more)

### Community 1 - "Node"
Cohesion: 0.12
Nodes (12): addUnique(), envEscape(), implicitPrefix(), isPureStd(), localFunc(), sortedKeys(), BlobUse, EnvUse (+4 more)

### Community 2 - "testing.T"
Cohesion: 0.15
Nodes (38): gcpPyProject(), TestPythonOnGCPDefaultsAndWarnsWhenHandlerIsNotBound(), TestPythonOnGCPIsAForeignSourceFunction(), TestPythonOnGCPRefusals(), TestPythonOnGCPWarnsOnlyWhenTheSetupFileIsMainPy(), NewPython(), analyzePython(), itoa() (+30 more)

### Community 3 - "File"
Cohesion: 0.06
Nodes (38): Artifact, bindKey, Blob, BlobUse, Decl, declKind, EnvUse, EnvVar (+30 more)

### Community 4 - "functionDriver"
Cohesion: 0.16
Nodes (10): FunctionDeps, functionDriver, inspected, operation, strArray(), buildSettings(), grantsJSON(), newFunctionDriver() (+2 more)

### Community 6 - "gobuild_test.go"
Cohesion: 0.19
Nodes (28): main(), run(), runGenerate(), call, Runner, Spec, Build(), Exec() (+20 more)

### Community 7 - "Root"
Cohesion: 0.15
Nodes (11): Module, checkGCPSourceZip(), checkMarkerEntry(), checkTree(), exists(), ReadModule(), readModuleAt(), checkGCPGoZip() (+3 more)

### Community 8 - "Open"
Cohesion: 0.13
Nodes (18): Foreign, TestGoZipLimits(), Open(), TestAnAbsoluteLinkInsideTheRootIsRefusedAndNamed(), TestASwapBetweenCheckAndReadIsRejected(), TestReadDirIsSortedByName(), TestReadsInsideAndRejectsLinksOutside(), TestWriteFileAtomic() (+10 more)

### Community 9 - "github.com/elaous/cloudgear/cli/internal/analyze/tsfront.Node"
Cohesion: 0.10
Nodes (12): accessFound, Analyzer, tallies, tally, addUnique(), declFunction(), memberNameOf(), plainLiteral() (+4 more)

### Community 10 - "main.go"
Cohesion: 0.10
Nodes (7): TestGandiBoundsResponseAndHasTimeout(), newGandiDriver(), sourceEntry(), TestSourceFunctionIsRefusedBeforeAnyCallWhenRuntimeOrEntryPointIsInvalid(), TestSourceFunctionUpdatePatchesAChangedEntryPoint(), TestSourceFunctionUploadsTheZipAsItIsWithItsRuntimeAndEntryPoint(), apiError

### Community 11 - "site/validate.go"
Cohesion: 0.15
Nodes (16): TestWebSiteDeclWithCorsAndFiles(), cacheMatches(), stringsValue(), AssertCorsRules(), assertGlobs(), AssertSiteFiles(), assertStrings(), AssertWebSiteDocuments() (+8 more)

### Community 12 - "Model"
Cohesion: 0.05
Nodes (43): foreignBlob, foreignBlobUse, foreignEvent, foreignRoute, foreignSchedule, foreignSecretStore, foreignSecretUse, foreignSetup (+35 more)

### Community 13 - "apply.go"
Cohesion: 0.10
Nodes (18): options, ask(), assertNoUnsavedState(), driverEnv(), findUnsavedStates(), gitUserName(), parseExtraTags(), printDeployed() (+10 more)

### Community 14 - "node.go"
Cohesion: 0.15
Nodes (11): Load(), recoverTo(), TestLoadStopsAtTheDeadline(), convert(), firstSyntaxError(), newSpend(), parseSource(), Physical() (+3 more)

### Community 17 - "Binding"
Cohesion: 0.18
Nodes (9): Artifact, Binding, Blob, Event, newCall, Route, Router, SecretStore (+1 more)

### Community 18 - "s3_test.go"
Cohesion: 0.07
Nodes (59): harness, awsCert(), bucketStore(), newEdgeValidator(), TestCacheAndInstanceDuplicatesAgainstModel(), TestCDNDeclValidate(), TestDeclValidationWithoutSyntaxTree(), TestDNSDeclSuccess() (+51 more)

### Community 19 - "network.go"
Cohesion: 0.14
Nodes (17): BlobDecl, Cache, CacheDecl, CacheRuleDecl, CorsRuleDecl, Instance, InstanceDecl, NetworkDecl (+9 more)

### Community 20 - "Binding"
Cohesion: 0.16
Nodes (9): firstIdentifier(), inStore(), isLiteral(), isLoad(), isScopeNode(), bindKind, Ref, refKind (+1 more)

### Community 21 - "Project"
Cohesion: 0.15
Nodes (14): newBudget(), checkForbiddenImport(), dottedText(), forbiddenDotted(), parentName(), refFor(), position(), unsupported() (+6 more)

### Community 24 - "secrets_test.go"
Cohesion: 0.10
Nodes (43): CheckEnvFileIgnored(), CheckEnvironment(), Groups(), open(), Region(), Set(), Status(), basic() (+35 more)

### Community 25 - "Node"
Cohesion: 0.28
Nodes (7): errNotConstOr(), stringValue(), unescape(), enclosingClass(), firstParam(), Node, Schedule

### Community 26 - "sitesync.go"
Cohesion: 0.05
Nodes (53): fakeContext, s3Driver, gcsDriver, gcsTarget, checkBucketAbsent(), createBucketError(), s3Tags(), specOptions() (+45 more)

### Community 27 - "bundles_test.go"
Cohesion: 0.20
Nodes (9): fakeBundles, Reader, BundleReader, zipBundles, hashContents(), includedPath(), readRegular(), TestHashContentsOrdersIncludedFilesByUTF16LikeHashBundle() (+1 more)

### Community 28 - "golang_test.go"
Cohesion: 0.14
Nodes (41): TestGoRuntimeAndEntryPointNeedProviderGCP(), NewGo(), analyzeGo(), analyzeGoWith(), balanced(), goProject(), replaceProject(), TestGoAcceptsALinkInsideAReplaceTargetThatStaysInTheRoot() (+33 more)

### Community 30 - "index_test.go"
Cohesion: 0.13
Nodes (26): APIKey(), init(), NewDrivers(), desired(), newFake(), outputsMap(), serveNeon(), stored() (+18 more)

### Community 31 - "route53.go"
Cohesion: 0.12
Nodes (5): fakeRoute53, route53API, route53Driver, TestRoute53FindsWildcardStoredAsOctalEscape(), TestRoute53UpsertGetAndRemove()

### Community 33 - ".call"
Cohesion: 0.35
Nodes (3): gandiDriver, TestGandiDriverUsesRelativePathsAndTreatsMissingAsAbsent(), gandiFormat()

### Community 35 - "DesiredEntries"
Cohesion: 0.17
Nodes (15): TestMailerBlockDecodesWithTokenAndRegion(), capability(), DesiredEntries(), idOf(), mapCronError(), providerOfType(), scheduleType(), slicePhysical() (+7 more)

### Community 36 - "Result"
Cohesion: 0.15
Nodes (14): TestFrontendForPicksTheLanguageByExtension(), frontendFor(), Result, generatePython(), normalizeParity(), TestPythonAndGoVariantsGenerateTheSameModel(), TestPythonCrossLanguageFixtures(), compareGolden() (+6 more)

### Community 37 - "policy.go"
Cohesion: 0.17
Nodes (14): Policy, PolicyDecl, storePolicy, assertPolicyDocument(), assertPolicyName(), broadStatements(), bucketWildcard(), contains2() (+6 more)

### Community 38 - "Schedule"
Cohesion: 0.20
Nodes (7): CronDecl, Schedule, ScheduleDecl, scheduledMethod, addSchedules(), cronTagged(), sameSchedule()

### Community 39 - "testing.T"
Cohesion: 0.12
Nodes (26): TestBlobOperationsMatchThePackage(), gcpGoProject(), gcpGoSource(), TestCheckGCPSourceZipMarker(), TestGoOnGCPDefaultsTheRuntimeAndEntryPoint(), TestGoOnGCPIsAForeignSourceFunction(), TestGoOnGCPRefusals(), writeEntriesZip() (+18 more)

### Community 41 - "functions.go"
Cohesion: 0.21
Nodes (3): grantsFailed, operationFailed, serviceAccountIdFor()

### Community 44 - "bundles_test.go"
Cohesion: 0.44
Nodes (9): NewReader(), setup(), TestReadBundleRefusesAbsoluteBundlePath(), TestReadBundleRefusesBundleOutsideConfigDir(), TestReadBundleRefusesLinkedFiles(), TestReadBundleRejectsChangedContent(), TestReadBundleRejectsEscapingInclude(), TestReadBundleVerifiesHashAndKeepsIncludedFiles() (+1 more)

### Community 45 - "github.com/elaous/cloudgear/cli/internal/jsonx.Value"
Cohesion: 0.25
Nodes (6): finiteJSON(), num(), str(), jsonStringOf(), str(), strs()

### Community 48 - "frontend.go"
Cohesion: 0.50
Nodes (3): EnvUse, EnvVar, SourceRef

### Community 56 - "desired.go"
Cohesion: 0.13
Nodes (18): attachedSpec(), checkCloudFunctionSource(), databaseEnv(), gcpSourceRuntimeList(), globMatches(), kvObject(), localeCompare(), m() (+10 more)

### Community 68 - "generate.go"
Cohesion: 0.09
Nodes (30): BundleSpec, carriedOrigins, Options, assertIDs(), newRoute53Driver(), fitName(), TestGoProjectNameComesFromTheModuleRootForASubdirectoryEntry(), runtimeOf() (+22 more)

### Community 79 - "main_test.go"
Cohesion: 0.20
Nodes (20): golden, result, resolvedVersion(), build(), compare(), loadGoldens(), runCLI(), stateCaseName() (+12 more)

### Community 88 - "cron.go"
Cohesion: 0.23
Nodes (14): cronField, Declined, checkEventBridgeCron(), mapCron(), normalizeCron(), cronFieldValue(), expandDaysOfWeek(), isASCII() (+6 more)

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/cli`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 217 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **14 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `fakeCloud` connect `github.com/aws/aws-sdk-go-v2/service/lambda.Options` to `github.com/aws/aws-sdk-go-v2/service/s3.Options`, `.CreateEventBus`, `fakeCloud`, `main.go`, `fakeDNS`, `s3_test.go`, `.AttachRolePolicy`?**
  _High betweenness centrality (0.102) - this node is a cross-community bridge._
- **What connects `github.com/elaous/cloudgear/cli` to the rest of the system?**
  _1 weakly-connected nodes found - possible missing edges._
- **Should `edge.go` be split into smaller, more focused modules?**
  _Cohesion score 0.09528214616096208 - nodes in this community are weakly interconnected._
- **Why does `Project` connect `Project` to `Node`, `Root`, `node.go`, `go_pkg_strings`, `.subscript`, `Binding`, `Binding`, `Node`?**
  _High betweenness centrality (0.036) - this node is a cross-community bridge._
- **Should `Node` be split into smaller, more focused modules?**
  _Cohesion score 0.11819727891156463 - nodes in this community are weakly interconnected._
- **Why does `open()` connect `secrets_test.go` to `Open`, `Model`, `functionDriver`?**
  _High betweenness centrality (0.034) - this node is a cross-community bridge._
- **Should `testing.T` be split into smaller, more focused modules?**
  _Cohesion score 0.145748987854251 - nodes in this community are weakly interconnected._