# Graph Report - cli  (2026-12-13)

## Corpus Check
- 311 files · ~303,649 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 8 file(s) not represented in the graph (top: .cdn 2, .prototxt 2, .warnings 2)

## Summary
- 1606 nodes · 5348 edges · 48 communities (38 shown, 10 thin omitted)
- Extraction: 81% EXTRACTED · 19% INFERRED · 0% AMBIGUOUS · INFERRED: 1029 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `e0047ed1`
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
- functions.go
- Frontend
- foreignmodel.go
- Model
- node.go
- tomlReader
- Node
- s3_test.go
- blob.go
- Binding
- pyfront/load.go
- github.com/elaous/cloudgear/cli
- DesiredEntry
- secrets_test.go
- pyfront/scan.go
- .Create
- bundles_test.go
- golang_test.go
- index_test.go
- route53.go
- .call
- main.go
- crosslang_test.go
- policy.go
- config/validate.go
- gcpGoProject
- checkMarkerEntry
- frontendFor
- limited
- Unsupported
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
9. `GenerateWith()` - 35 edges
10. `analyzeGo()` - 35 edges

## Surprising Connections (you probably didn't know these)
- `InBatches()` --calls--> `run()`  [INFERRED]
  internal/drivers/sitesync/sitesync.go → cmd/cloudgear/main.go
- `TestEnvFileGuard()` --calls--> `run()`  [INFERRED]
  internal/secrets/secrets_test.go → cmd/cloudgear/main.go
- `parse()` --calls--> `value`  [INFERRED]
  cmd/cloudgear/main.go → internal/analyze/pyfront/fold.go
- `retried()` --calls--> `run()`  [INFERRED]
  internal/drivers/gcp/functions.go → cmd/cloudgear/main.go
- `runApply()` --calls--> `CheckEnvironment()`  [EXTRACTED]
  cmd/cloudgear/apply.go → internal/secrets/secrets.go

## Import Cycles
- None detected.

## Communities (48 total, 10 thin omitted)

### Community 0 - "edge.go"
Cohesion: 0.06
Nodes (57): API, Cache, CacheDecl, CacheRuleDecl, CDN, CDNDecl, CertDecl, Certificate (+49 more)

### Community 1 - "Node"
Cohesion: 0.14
Nodes (5): envEscape(), implicitPrefix(), isPureStd(), BlobUse, walker

### Community 2 - "testing.T"
Cohesion: 0.10
Nodes (60): TestBlobOperationsMatchThePackage(), gcpPyProject(), TestPythonOnGCPDefaultsAndWarnsWhenHandlerIsNotBound(), TestPythonOnGCPIsAForeignSourceFunction(), TestPythonOnGCPRefusals(), TestPythonOnGCPWarnsOnlyWhenTheSetupFileIsMainPy(), NewPython(), analyzePython() (+52 more)

### Community 3 - "File"
Cohesion: 0.07
Nodes (36): Artifact, bindKey, Blob, BlobUse, Decl, declKind, EnvUse, EnvVar (+28 more)

### Community 4 - "functionDriver"
Cohesion: 0.16
Nodes (10): FunctionDeps, functionDriver, inspected, operation, buildSettings(), grantsJSON(), newFunctionDriver(), previousGrants() (+2 more)

### Community 6 - "gobuild_test.go"
Cohesion: 0.09
Nodes (45): options, ask(), assertNoUnsavedState(), driverEnv(), findUnsavedStates(), gitUserName(), parseExtraTags(), printDeployed() (+37 more)

### Community 7 - "Root"
Cohesion: 0.14
Nodes (11): Module, checkGCPSourceZip(), checkTree(), exists(), ReadModule(), readModuleAt(), checkGCPGoZip(), checkGoZip() (+3 more)

### Community 8 - "Open"
Cohesion: 0.11
Nodes (24): Foreign, architectureIn(), DeclaredArchitecture(), Load(), recoverTo(), TestGoZipLimits(), Load(), recoverTo() (+16 more)

### Community 9 - "github.com/elaous/cloudgear/cli/internal/analyze/tsfront.Node"
Cohesion: 0.06
Nodes (28): accessFound, Analyzer, certResolver, CronDecl, Policy, PolicyDecl, Schedule, ScheduleDecl (+20 more)

### Community 10 - "functions.go"
Cohesion: 0.09
Nodes (14): grantsFailed, operationFailed, sourceEntry(), TestSourceFunctionIsRefusedBeforeAnyCallWhenRuntimeOrEntryPointIsInvalid(), TestSourceFunctionUpdatePatchesAChangedEntryPoint(), TestSourceFunctionUploadsTheZipAsItIsWithItsRuntimeAndEntryPoint(), corsOf(), sameJSON() (+6 more)

### Community 11 - "Frontend"
Cohesion: 0.11
Nodes (6): Frontend, Go, Python, ProjectName(), ProjectName(), projectName()

### Community 12 - "foreignmodel.go"
Cohesion: 0.16
Nodes (19): foreignBlob, foreignBlobUse, foreignEvent, foreignRoute, foreignSchedule, foreignSecretStore, foreignSecretUse, foreignSetup (+11 more)

### Community 13 - "Model"
Cohesion: 0.22
Nodes (11): Input, Model, foreignFunction(), foreignNameOf(), zipHeader(), gcpRuntimeList(), gcpSourceSettings(), goFunction() (+3 more)

### Community 14 - "node.go"
Cohesion: 0.19
Nodes (8): convert(), firstSyntaxError(), newSpend(), parseSource(), position(), budget, syntaxError, Unsupported

### Community 17 - "Node"
Cohesion: 0.17
Nodes (15): newBudget(), unsupported(), isNone(), isLiteral(), args, Artifact, Blob, Event (+7 more)

### Community 18 - "s3_test.go"
Cohesion: 0.07
Nodes (47): fakeDNS, harness, noWrites(), TestCertificateAdoptIsNilWithoutAMatchAndRecordsADifferentKey(), TestCertificateAdoptPicksTheIssuedOneThatExpiresLast(), TestLambdaAdoptExportsTheRolePolicies(), TestLambdaAdoptIsNilWhenTheFunctionIsMissing(), TestLambdaAdoptRefusesAContainerImage() (+39 more)

### Community 19 - "blob.go"
Cohesion: 0.36
Nodes (4): BlobDecl, Use, parseBlobURI(), sameOptions()

### Community 20 - "Binding"
Cohesion: 0.11
Nodes (12): errNotConstOr(), stringValue(), unescape(), firstIdentifier(), inStore(), isLoad(), isScopeNode(), Binding (+4 more)

### Community 21 - "pyfront/load.go"
Cohesion: 0.26
Nodes (9): checkForbiddenImport(), dottedText(), forbiddenDotted(), parentName(), refFor(), importBinding, ImportRef, Module (+1 more)

### Community 23 - "DesiredEntry"
Cohesion: 0.12
Nodes (14): fakeContext, s3Driver, s3Tags(), specOptions(), differences(), optionString(), outputsOf(), outputString() (+6 more)

### Community 24 - "secrets_test.go"
Cohesion: 0.09
Nodes (43): CheckEnvFileIgnored(), CheckEnvironment(), Groups(), open(), Region(), Set(), Status(), basic() (+35 more)

### Community 25 - "pyfront/scan.go"
Cohesion: 0.15
Nodes (9): addUnique(), enclosingClass(), firstParam(), localFunc(), sortedKeys(), EnvUse, EnvVar, pathVar (+1 more)

### Community 26 - ".Create"
Cohesion: 0.10
Nodes (28): gcsDriver, gcsTarget, accessPrevention(), locationOf(), manifestOutputs(), withoutNulls(), DiffSite(), Discard() (+20 more)

### Community 27 - "bundles_test.go"
Cohesion: 0.14
Nodes (18): fakeBundles, File, Reader, BundleReader, zipBundles, hashContents(), includedPath(), NewReader() (+10 more)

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
Cohesion: 0.12
Nodes (8): gandiDriver, BundleSpec, Options, TestGandiBoundsResponseAndHasTimeout(), TestGandiDriverUsesRelativePathsAndTreatsMissingAsAbsent(), gandiFormat(), newGandiDriver(), newRoute53Driver()

### Community 35 - "main.go"
Cohesion: 0.16
Nodes (5): mailAddressDomain(), onDomain(), Generate(), TestMailerDeclarationsAreChecked(), TestMailerIsDeclaredAndPermitted()

### Community 36 - "crosslang_test.go"
Cohesion: 0.26
Nodes (11): EnvUse, EnvVar, SourceRef, generatePython(), normalizeParity(), TestPythonAndGoVariantsGenerateTheSameModel(), TestPythonCrossLanguageFixtures(), compareGolden() (+3 more)

### Community 37 - "policy.go"
Cohesion: 0.32
Nodes (4): storePolicy, broadStatements(), bucketWildcard(), hasPolicyKey()

### Community 38 - "config/validate.go"
Cohesion: 0.48
Nodes (6): allDots(), AssertS3BucketName(), assertS3BucketName(), assertSecretName(), parseSecretPath(), validName()

### Community 39 - "gcpGoProject"
Cohesion: 0.40
Nodes (5): gcpGoProject(), gcpGoSource(), TestGoOnGCPDefaultsTheRuntimeAndEntryPoint(), TestGoOnGCPIsAForeignSourceFunction(), TestGoOnGCPRefusals()

### Community 40 - "checkMarkerEntry"
Cohesion: 0.50
Nodes (3): checkMarkerEntry(), TestCheckGCPSourceZipMarker(), writeEntriesZip()

### Community 56 - "desired.go"
Cohesion: 0.05
Nodes (58): assertPolicyDocument(), filled(), finiteJSON(), jsTruthy(), jsUnits(), cacheMatches(), stringsValue(), num() (+50 more)

### Community 68 - "generate.go"
Cohesion: 0.11
Nodes (29): carriedOrigins, Result, assertIDs(), fitName(), serviceAccountIdFor(), TestGoProjectNameComesFromTheModuleRootForASubdirectoryEntry(), runtimeOf(), blobEnvVar() (+21 more)

### Community 79 - "main_test.go"
Cohesion: 0.20
Nodes (20): golden, result, resolvedVersion(), build(), compare(), loadGoldens(), runCLI(), stateCaseName() (+12 more)

### Community 88 - "cron.go"
Cohesion: 0.23
Nodes (14): cronField, Declined, checkEventBridgeCron(), mapCron(), normalizeCron(), cronFieldValue(), expandDaysOfWeek(), isASCII() (+6 more)

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/cli`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 214 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **10 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `fakeCloud` connect `fakeCloud` to `github.com/aws/aws-sdk-go-v2/service/s3.Options`, `.CreateEventBus`, `s3_test.go`, `.Create`, `github.com/aws/aws-sdk-go-v2/service/lambda.Options`?**
  _High betweenness centrality (0.091) - this node is a cross-community bridge._
- **What connects `github.com/elaous/cloudgear/cli` to the rest of the system?**
  _1 weakly-connected nodes found - possible missing edges._
- **Should `edge.go` be split into smaller, more focused modules?**
  _Cohesion score 0.055246913580246915 - nodes in this community are weakly interconnected._
- **Why does `walker` connect `Node` to `pyfront/scan.go`, `Binding`, `Node`?**
  _High betweenness centrality (0.038) - this node is a cross-community bridge._
- **Should `Node` be split into smaller, more focused modules?**
  _Cohesion score 0.14492753623188406 - nodes in this community are weakly interconnected._
- **Why does `Node` connect `Node` to `Node`, `node.go`, `Binding`, `pyfront/load.go`, `pyfront/scan.go`?**
  _High betweenness centrality (0.037) - this node is a cross-community bridge._
- **Should `testing.T` be split into smaller, more focused modules?**
  _Cohesion score 0.10291858678955453 - nodes in this community are weakly interconnected._