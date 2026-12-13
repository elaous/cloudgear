# Graph Report - cli  (2026-12-13)

## Corpus Check
- 317 files · ~310,290 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 8 file(s) not represented in the graph (top: .cdn 2, .prototxt 2, .warnings 2)

## Summary
- 1747 nodes · 5990 edges · 57 communities (51 shown, 6 thin omitted)
- Extraction: 80% EXTRACTED · 20% INFERRED · 0% AMBIGUOUS · INFERRED: 1227 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `aab81ea3`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- edge.go
- Node
- testing.T
- File
- functionDriver
- fakeCloud
- gobuild_test.go
- Root
- Open
- github.com/elaous/cloudgear/cli/internal/analyze/tsfront.Node
- main.go
- site/validate.go
- foreignmodel.go
- apply.go
- node.go
- go_pkg_strings
- analyze.go
- github.com/elaous/cloudgear/cli/internal/jsonx.Object
- s3_test.go
- network.go
- Binding
- .pos
- github.com/elaous/cloudgear/cli
- secrets_test.go
- go_pkg_strconv
- sitesync.go
- github.com/elaous/cloudgear/cli/internal/state.Entry
- golang_test.go
- callgraph.go
- index_test.go
- route53.go
- .call
- DesiredEntries
- loopCallsModel
- policy.go
- .Analyze
- testing.T
- Module
- decl_test.go
- Function
- Frontend
- bundles_test.go
- github.com/elaous/cloudgear/cli/internal/jsonx.Value
- Node
- .analyze
- main.go
- .functionFor
- checkGCPSourceZip
- config/validate.go
- frontendFor
- desired.go
- generate.go
- main_test.go
- cron.go

## God Nodes (most connected - your core abstractions)
1. `Node` - 108 edges
2. `Analyzer` - 101 edges
3. `fakeCloud` - 60 edges
4. `Project` - 58 edges
5. `walker` - 58 edges
6. `Model` - 55 edges
7. `walker` - 52 edges
8. `File` - 43 edges
9. `analyzePython()` - 39 edges
10. `pyProject()` - 36 edges

## Surprising Connections (you probably didn't know these)
- `parse()` --calls--> `value`  [INFERRED]
  cmd/cloudgear/main.go → internal/analyze/pyfront/fold.go
- `TestEnvFileGuard()` --calls--> `run()`  [INFERRED]
  internal/secrets/secrets_test.go → cmd/cloudgear/main.go
- `InBatches()` --calls--> `run()`  [INFERRED]
  internal/drivers/sitesync/sitesync.go → cmd/cloudgear/main.go
- `retried()` --calls--> `run()`  [INFERRED]
  internal/drivers/gcp/functions.go → cmd/cloudgear/main.go
- `Build()` --calls--> `run()`  [INFERRED]
  internal/gobuild/gobuild.go → cmd/cloudgear/main.go

## Import Cycles
- None detected.

## Communities (57 total, 6 thin omitted)

### Community 0 - "edge.go"
Cohesion: 0.12
Nodes (27): API, CDN, CDNDecl, CertDecl, Certificate, Dns, DNSDecl, edgeValidator (+19 more)

### Community 1 - "Node"
Cohesion: 0.11
Nodes (15): ownerOf(), addUnique(), enclosingClass(), envEscape(), firstParam(), implicitPrefix(), isPureStd(), localFunc() (+7 more)

### Community 2 - "testing.T"
Cohesion: 0.13
Nodes (41): Python, gcpPyProject(), TestPythonOnGCPDefaultsAndWarnsWhenHandlerIsNotBound(), TestPythonOnGCPIsAForeignSourceFunction(), TestPythonOnGCPRefusals(), TestPythonOnGCPWarnsOnlyWhenTheSetupFileIsMainPy(), NewPython(), analyzePython() (+33 more)

### Community 3 - "File"
Cohesion: 0.05
Nodes (43): Artifact, bindKey, Blob, BlobUse, Decl, declKind, EnvUse, EnvVar (+35 more)

### Community 4 - "functionDriver"
Cohesion: 0.18
Nodes (9): FunctionDeps, functionDriver, inspected, operation, buildSettings(), grantsJSON(), newFunctionDriver(), previousGrants() (+1 more)

### Community 6 - "gobuild_test.go"
Cohesion: 0.25
Nodes (24): call, Runner, Spec, Build(), Exec(), physicalDirInside(), fake(), needGo() (+16 more)

### Community 7 - "Root"
Cohesion: 0.09
Nodes (15): fakeBundles, Reader, BundleReader, zipBundles, Module, checkTree(), exists(), ProjectName() (+7 more)

### Community 8 - "Open"
Cohesion: 0.11
Nodes (22): Foreign, foreignFunction(), architectureIn(), DeclaredArchitecture(), ProjectName(), projectNameOf(), Open(), TestAnAbsoluteLinkInsideTheRootIsRefusedAndNamed() (+14 more)

### Community 9 - "github.com/elaous/cloudgear/cli/internal/analyze/tsfront.Node"
Cohesion: 0.12
Nodes (12): accessFound, Analyzer, certResolver, arguments(), functionNode(), propName(), stringLiteral(), undecodable() (+4 more)

### Community 10 - "main.go"
Cohesion: 0.12
Nodes (7): grantsFailed, operationFailed, sourceEntry(), TestSourceFunctionIsRefusedBeforeAnyCallWhenRuntimeOrEntryPointIsInvalid(), TestSourceFunctionUpdatePatchesAChangedEntryPoint(), TestSourceFunctionUploadsTheZipAsItIsWithItsRuntimeAndEntryPoint(), apiError

### Community 11 - "site/validate.go"
Cohesion: 0.16
Nodes (15): cacheMatches(), stringsValue(), AssertCorsRules(), assertGlobs(), AssertSiteFiles(), assertStrings(), AssertWebSiteDocuments(), hasWhitespace() (+7 more)

### Community 12 - "foreignmodel.go"
Cohesion: 0.20
Nodes (17): foreignBlob, foreignBlobUse, foreignEvent, foreignRoute, foreignSchedule, foreignSecretStore, foreignSecretUse, foreignSetup (+9 more)

### Community 13 - "apply.go"
Cohesion: 0.13
Nodes (15): ask(), assertNoUnsavedState(), driverEnv(), findUnsavedStates(), gitUserName(), parseExtraTags(), printDeployed(), runApply() (+7 more)

### Community 14 - "node.go"
Cohesion: 0.18
Nodes (7): convert(), firstSyntaxError(), parseSource(), position(), budget, syntaxError, Unsupported

### Community 15 - "go_pkg_strings"
Cohesion: 0.27
Nodes (3): shorten(), parentName(), recoverTo()

### Community 16 - "analyze.go"
Cohesion: 0.09
Nodes (19): IncludeFile, JwtSettings, routeSettings, Unsupported, compiledExtension(), declaredNameOf(), firstParameter(), firstUnits() (+11 more)

### Community 17 - "github.com/elaous/cloudgear/cli/internal/jsonx.Object"
Cohesion: 0.11
Nodes (18): s3Driver, gcsDriver, checkBucketAbsent(), createBucketError(), s3Tags(), specOptions(), accessPrevention(), corsOf() (+10 more)

### Community 18 - "s3_test.go"
Cohesion: 0.06
Nodes (50): fakeDNS, harness, noWrites(), TestCertificateAdoptIsNilWithoutAMatchAndRecordsADifferentKey(), TestCertificateAdoptPicksTheIssuedOneThatExpiresLast(), TestLambdaAdoptExportsTheRolePolicies(), TestLambdaAdoptIsNilWhenTheFunctionIsMissing(), TestLambdaAdoptRefusesAContainerImage() (+42 more)

### Community 19 - "network.go"
Cohesion: 0.09
Nodes (19): BlobDecl, Cache, CacheDecl, CacheRuleDecl, CorsRuleDecl, Instance, InstanceDecl, Mailer (+11 more)

### Community 20 - "Binding"
Cohesion: 0.15
Nodes (11): firstIdentifier(), inStore(), isLiteral(), isLoad(), isScopeNode(), Binding, bindKind, Project (+3 more)

### Community 21 - ".pos"
Cohesion: 0.14
Nodes (13): newBudget(), unsupported(), isNone(), args, Artifact, Blob, Event, newCall (+5 more)

### Community 24 - "secrets_test.go"
Cohesion: 0.09
Nodes (43): CheckEnvFileIgnored(), CheckEnvironment(), Groups(), open(), Region(), Set(), Status(), basic() (+35 more)

### Community 25 - "go_pkg_strconv"
Cohesion: 0.33
Nodes (3): errNotConstOr(), unescape(), value

### Community 26 - "sitesync.go"
Cohesion: 0.13
Nodes (24): gcsTarget, DiffSite(), Discard(), Fingerprint(), InBatches(), ReadFiles(), ReadManifest(), Remove() (+16 more)

### Community 27 - "github.com/elaous/cloudgear/cli/internal/state.Entry"
Cohesion: 0.17
Nodes (11): fakeContext, differences(), optionString(), outputsOf(), outputString(), wantedOf(), client, database (+3 more)

### Community 28 - "golang_test.go"
Cohesion: 0.14
Nodes (42): TestGoLoopDetection(), TestGoRuntimeAndEntryPointNeedProviderGCP(), NewGo(), analyzeGo(), analyzeGoWith(), balanced(), goProject(), replaceProject() (+34 more)

### Community 29 - "callgraph.go"
Cohesion: 0.19
Nodes (15): Call, Graph, pair, Site, siteRecord, cyclic(), nodes(), sortPositions() (+7 more)

### Community 30 - "index_test.go"
Cohesion: 0.13
Nodes (26): APIKey(), init(), NewDrivers(), desired(), newFake(), outputsMap(), serveNeon(), stored() (+18 more)

### Community 31 - "route53.go"
Cohesion: 0.11
Nodes (6): fakeRoute53, route53API, route53Driver, newRoute53Driver(), TestRoute53FindsWildcardStoredAsOctalEscape(), TestRoute53UpsertGetAndRemove()

### Community 33 - ".call"
Cohesion: 0.24
Nodes (5): gandiDriver, TestGandiBoundsResponseAndHasTimeout(), TestGandiDriverUsesRelativePathsAndTreatsMissingAsAbsent(), gandiFormat(), newGandiDriver()

### Community 35 - "DesiredEntries"
Cohesion: 0.17
Nodes (15): TestMailerBlockDecodesWithTokenAndRegion(), capability(), DesiredEntries(), idOf(), mapCronError(), providerOfType(), scheduleType(), slicePhysical() (+7 more)

### Community 36 - "loopCallsModel"
Cohesion: 0.25
Nodes (11): loopCallsModel(), stripSites(), TestEveryFrontEndCountsStoreCallsAndFlagsLoops(), generatePython(), normalizeParity(), TestPythonAndGoVariantsGenerateTheSameModel(), TestPythonCrossLanguageFixtures(), compareGolden() (+3 more)

### Community 37 - "policy.go"
Cohesion: 0.20
Nodes (13): Policy, PolicyDecl, storePolicy, assertPolicyDocument(), assertPolicyName(), broadStatements(), bucketWildcard(), filled() (+5 more)

### Community 38 - ".Analyze"
Cohesion: 0.11
Nodes (12): Schedule, scheduledMethod, decoratesSignature(), mergeOptions(), plainMethod(), memberNameOf(), plainLiteral(), decoratedMethod() (+4 more)

### Community 39 - "testing.T"
Cohesion: 0.08
Nodes (39): TestBlobOperationsMatchThePackage(), gcpGoProject(), gcpGoSource(), TestCheckGCPSourceZipMarker(), TestGoOnGCPDefaultsTheRuntimeAndEntryPoint(), TestGoOnGCPIsAForeignSourceFunction(), TestGoOnGCPRefusals(), writeEntriesZip() (+31 more)

### Community 40 - "Module"
Cohesion: 0.20
Nodes (9): checkForbiddenImport(), dottedText(), forbiddenDotted(), Load(), refFor(), newSpend(), importBinding, ImportRef (+1 more)

### Community 41 - "decl_test.go"
Cohesion: 0.24
Nodes (15): awsCert(), bucketStore(), newEdgeValidator(), TestCacheAndInstanceDuplicatesAgainstModel(), TestCDNDeclValidate(), TestCertDeclDuplicateAndSuccess(), TestDeclValidationWithoutSyntaxTree(), TestDNSDeclSuccess() (+7 more)

### Community 42 - "Function"
Cohesion: 0.13
Nodes (9): Function, Route, SourceRef, Use, BundleSpec, assertIDs(), TestLoopNoticesNameEachCallInALoop(), checkSecrets() (+1 more)

### Community 43 - "Frontend"
Cohesion: 0.18
Nodes (3): Frontend, Go, projectName()

### Community 44 - "bundles_test.go"
Cohesion: 0.38
Nodes (9): NewReader(), setup(), TestReadBundleRefusesAbsoluteBundlePath(), TestReadBundleRefusesBundleOutsideConfigDir(), TestReadBundleRefusesLinkedFiles(), TestReadBundleRejectsChangedContent(), TestReadBundleRejectsEscapingInclude(), TestReadBundleVerifiesHashAndKeepsIncludedFiles() (+1 more)

### Community 45 - "github.com/elaous/cloudgear/cli/internal/jsonx.Value"
Cohesion: 0.32
Nodes (4): finiteJSON(), jsonStringOf(), str(), strs()

### Community 46 - "Node"
Cohesion: 0.22
Nodes (6): stringValue(), calleeName(), firstOfType(), inLoop(), isIterationCallback(), Node

### Community 47 - ".analyze"
Cohesion: 0.24
Nodes (9): Input, foreignNameOf(), gcpRuntimeList(), gcpSourceSettings(), goFunction(), goNeutral(), readGo(), pyFunction() (+1 more)

### Community 48 - "main.go"
Cohesion: 0.18
Nodes (9): EnvUse, EnvVar, options, main(), parse(), run(), runGenerate(), mailAddressDomain() (+1 more)

### Community 49 - ".functionFor"
Cohesion: 0.09
Nodes (18): Resource, Store, StoreCall, tallies, tally, addUnique(), contains(), declFunction() (+10 more)

### Community 50 - "checkGCPSourceZip"
Cohesion: 0.39
Nodes (6): checkGCPSourceZip(), checkMarkerEntry(), checkGCPGoZip(), checkGoZip(), checkZip(), checkPythonZip()

### Community 51 - "config/validate.go"
Cohesion: 0.48
Nodes (6): allDots(), AssertS3BucketName(), assertS3BucketName(), assertSecretName(), parseSecretPath(), validName()

### Community 56 - "desired.go"
Cohesion: 0.14
Nodes (18): attachedSpec(), checkCloudFunctionSource(), databaseEnv(), gcpSourceRuntimeList(), globMatches(), kvObject(), localeCompare(), m() (+10 more)

### Community 68 - "generate.go"
Cohesion: 0.11
Nodes (31): ArtifactBuild, carriedOrigins, Options, Result, fitName(), serviceAccountIdFor(), runtimeOf(), blobEnvVar() (+23 more)

### Community 79 - "main_test.go"
Cohesion: 0.20
Nodes (20): golden, result, resolvedVersion(), build(), compare(), loadGoldens(), runCLI(), stateCaseName() (+12 more)

### Community 88 - "cron.go"
Cohesion: 0.17
Nodes (16): CronDecl, ScheduleDecl, cronField, Declined, checkEventBridgeCron(), mapCron(), normalizeCron(), cronFieldValue() (+8 more)

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/cli`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 220 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **6 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `fakeCloud` connect `fakeCloud` to `github.com/aws/aws-sdk-go-v2/service/s3.Options`, `.CreateEventBus`, `s3_test.go`, `.AttachRolePolicy`, `sitesync.go`?**
  _High betweenness centrality (0.082) - this node is a cross-community bridge._
- **What connects `github.com/elaous/cloudgear/cli` to the rest of the system?**
  _1 weakly-connected nodes found - possible missing edges._
- **Should `edge.go` be split into smaller, more focused modules?**
  _Cohesion score 0.11923076923076924 - nodes in this community are weakly interconnected._
- **Why does `Analyzer` connect `github.com/elaous/cloudgear/cli/internal/analyze/tsfront.Node` to `edge.go`, `policy.go`, `.Analyze`, `github.com/elaous/cloudgear/cli/internal/jsonx.Value`, `analyze.go`, `.functionFor`, `network.go`?**
  _High betweenness centrality (0.058) - this node is a cross-community bridge._
- **Should `Node` be split into smaller, more focused modules?**
  _Cohesion score 0.1090146750524109 - nodes in this community are weakly interconnected._
- **Why does `walker` connect `File` to `callgraph.go`?**
  _High betweenness centrality (0.048) - this node is a cross-community bridge._
- **Should `testing.T` be split into smaller, more focused modules?**
  _Cohesion score 0.13067552602436322 - nodes in this community are weakly interconnected._