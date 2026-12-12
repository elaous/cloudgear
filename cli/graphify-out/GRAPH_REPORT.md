# Graph Report - cli  (2026-12-12)

## Corpus Check
- 308 files · ~299,485 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 7 file(s) not represented in the graph (top: .cdn 2, .prototxt 2, .warnings 2)

## Summary
- 986 nodes · 3421 edges · 27 communities (22 shown, 5 thin omitted)
- Extraction: 78% EXTRACTED · 22% INFERRED · 0% AMBIGUOUS · INFERRED: 757 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `eba73034`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- config/validate.go
- Node
- testing.T
- File
- functionDriver
- go_pkg_strings
- gobuild_test.go
- Root
- Open
- github.com/elaous/cloudgear/cli/internal/analyze/tsfront.Node
- functions.go
- Frontend
- foreignmodel.go
- Model
- node.go
- main.go
- tomlReader
- debuglog.go
- .addResource
- BlobDecl
- .readForeign
- limited
- github.com/elaous/cloudgear/cli
- desired.go
- generate.go
- main_test.go
- cron.go

## God Nodes (most connected - your core abstractions)
1. `Node` - 97 edges
2. `Project` - 58 edges
3. `walker` - 51 edges
4. `File` - 42 edges
5. `walker` - 42 edges
6. `Analyzer` - 39 edges
7. `analyzePython()` - 37 edges
8. `goProject()` - 35 edges
9. `analyzeGo()` - 35 edges
10. `GenerateWith()` - 35 edges

## Surprising Connections (you probably didn't know these)
- `parse()` --calls--> `value`  [INFERRED]
  cmd/cloudgear/main.go → internal/analyze/pyfront/fold.go
- `retried()` --calls--> `run()`  [INFERRED]
  internal/drivers/gcp/functions.go → cmd/cloudgear/main.go
- `Build()` --calls--> `run()`  [INFERRED]
  internal/gobuild/gobuild.go → cmd/cloudgear/main.go
- `frontendFor()` --references--> `Frontend`  [EXTRACTED]
  cmd/cloudgear/main.go → internal/analyze/frontend.go
- `runGenerate()` --calls--> `GenerateWith()`  [EXTRACTED]
  cmd/cloudgear/main.go → internal/generate/generate.go

## Import Cycles
- None detected.

## Communities (27 total, 5 thin omitted)

### Community 0 - "config/validate.go"
Cohesion: 0.48
Nodes (6): allDots(), AssertS3BucketName(), assertS3BucketName(), assertSecretName(), parseSecretPath(), validName()

### Community 1 - "Node"
Cohesion: 0.05
Nodes (48): newBudget(), stringValue(), checkForbiddenImport(), dottedText(), forbiddenDotted(), refFor(), position(), unsupported() (+40 more)

### Community 2 - "testing.T"
Cohesion: 0.06
Nodes (115): TestFrontendForPicksTheLanguageByExtension(), frontendFor(), TestBlobOperationsMatchThePackage(), gcpGoProject(), gcpGoSource(), gcpPyProject(), TestCheckGCPSourceZipMarker(), TestGoOnGCPDefaultsTheRuntimeAndEntryPoint() (+107 more)

### Community 3 - "File"
Cohesion: 0.07
Nodes (36): Artifact, bindKey, Blob, BlobUse, Decl, declKind, EnvUse, EnvVar (+28 more)

### Community 4 - "functionDriver"
Cohesion: 0.12
Nodes (11): BundleReader, FunctionDeps, functionDriver, inspected, operation, zipBundles, buildSettings(), grantsJSON() (+3 more)

### Community 5 - "go_pkg_strings"
Cohesion: 0.18
Nodes (4): Unsupported, errNotConstOr(), unescape(), parentName()

### Community 6 - "gobuild_test.go"
Cohesion: 0.18
Nodes (29): options, main(), parse(), run(), runGenerate(), call, Runner, Spec (+21 more)

### Community 7 - "Root"
Cohesion: 0.15
Nodes (12): Root, Module, checkGCPSourceZip(), checkMarkerEntry(), checkTree(), exists(), ReadModule(), readModuleAt() (+4 more)

### Community 8 - "Open"
Cohesion: 0.11
Nodes (26): Foreign, Option, architectureIn(), DeclaredArchitecture(), Load(), recoverTo(), readGo(), TestGoZipLimits() (+18 more)

### Community 9 - "github.com/elaous/cloudgear/cli/internal/analyze/tsfront.Node"
Cohesion: 0.05
Nodes (40): accessFound, Analyzer, API, CDN, Certificate, CronDecl, Dns, Mailer (+32 more)

### Community 10 - "functions.go"
Cohesion: 0.10
Nodes (10): grantsFailed, operationFailed, serviceAccountIdFor(), sourceEntry(), TestNodeFunctionStillBuildsIndexModuleWithHandlerEntryPoint(), TestSourceFunctionIsRefusedBeforeAnyCallWhenRuntimeOrEntryPointIsInvalid(), TestSourceFunctionUpdatePatchesAChangedEntryPoint(), TestSourceFunctionUploadsTheZipAsItIsWithItsRuntimeAndEntryPoint() (+2 more)

### Community 11 - "Frontend"
Cohesion: 0.11
Nodes (6): Frontend, Go, Python, ProjectName(), ProjectName(), projectName()

### Community 12 - "foreignmodel.go"
Cohesion: 0.24
Nodes (15): foreignBlob, foreignBlobUse, foreignEvent, foreignRoute, foreignSchedule, foreignSecretStore, foreignSecretUse, foreignSetup (+7 more)

### Community 13 - "Model"
Cohesion: 0.24
Nodes (11): Input, Model, foreignFunction(), foreignNameOf(), checkGCPForeign(), gcpRuntimeList(), gcpSourceSettings(), goFunction() (+3 more)

### Community 14 - "node.go"
Cohesion: 0.22
Nodes (6): convert(), firstSyntaxError(), parseSource(), budget, syntaxError, Unsupported

### Community 15 - "main.go"
Cohesion: 0.17
Nodes (7): ArtifactBuild, EnvUse, EnvVar, SourceRef, Use, mailAddressDomain(), onDomain()

### Community 17 - "debuglog.go"
Cohesion: 0.47
Nodes (3): Enabled(), Stderr(), Writer()

### Community 18 - ".addResource"
Cohesion: 0.40
Nodes (3): Resource, contains(), sameOptions()

### Community 56 - "desired.go"
Cohesion: 0.06
Nodes (50): jsonStringOf(), TestMailerBlockDecodesWithTokenAndRegion(), attachedSpec(), capability(), checkCloudFunctionSource(), databaseEnv(), DesiredEntries(), gcpSourceRuntimeList() (+42 more)

### Community 68 - "generate.go"
Cohesion: 0.09
Nodes (31): Option, BundleSpec, carriedOrigins, Options, Result, fitName(), TestGoProjectNameComesFromTheModuleRootForASubdirectoryEntry(), runtimeOf() (+23 more)

### Community 79 - "main_test.go"
Cohesion: 0.19
Nodes (20): golden, result, resolvedVersion(), build(), compare(), loadGoldens(), runCLI(), stateCaseName() (+12 more)

### Community 88 - "cron.go"
Cohesion: 0.23
Nodes (14): cronField, Declined, checkEventBridgeCron(), mapCron(), normalizeCron(), cronFieldValue(), expandDaysOfWeek(), isASCII() (+6 more)

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/cli`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 85 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **5 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Project` connect `Node` to `Open`, `go_pkg_strings`, `node.go`, `Root`?**
  _High betweenness centrality (0.064) - this node is a cross-community bridge._
- **What connects `github.com/elaous/cloudgear/cli` to the rest of the system?**
  _1 weakly-connected nodes found - possible missing edges._
- **Should `Node` be split into smaller, more focused modules?**
  _Cohesion score 0.052225141310405225 - nodes in this community are weakly interconnected._
- **Why does `Node` connect `Node` to `node.go`?**
  _High betweenness centrality (0.056) - this node is a cross-community bridge._
- **Should `testing.T` be split into smaller, more focused modules?**
  _Cohesion score 0.056022408963585436 - nodes in this community are weakly interconnected._
- **Why does `Root` connect `Root` to `Open`, `Node`, `File`, `go_pkg_strings`?**
  _High betweenness centrality (0.047) - this node is a cross-community bridge._
- **Should `File` be split into smaller, more focused modules?**
  _Cohesion score 0.06584766584766585 - nodes in this community are weakly interconnected._