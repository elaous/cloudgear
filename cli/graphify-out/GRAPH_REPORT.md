# Graph Report - cli  (2026-12-12)

## Corpus Check
- 309 files · ~302,281 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 7 file(s) not represented in the graph (top: .cdn 2, .prototxt 2, .warnings 2)

## Summary
- 1091 nodes · 3787 edges · 32 communities (27 shown, 5 thin omitted)
- Extraction: 78% EXTRACTED · 22% INFERRED · 0% AMBIGUOUS · INFERRED: 821 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `d969bfdd`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- edge.go
- Node
- testing.T
- File
- functionDriver
- .foldNode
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
- Project
- .addResource
- site/validate.go
- Binding
- pyfront/load.go
- github.com/elaous/cloudgear/cli
- functions_source_test.go
- pyfront/read.go
- pyfront/scan.go
- github.com/elaous/cloudgear/cli/internal/config.Function
- desired.go
- generate.go
- main_test.go
- cron.go

## God Nodes (most connected - your core abstractions)
1. `Node` - 97 edges
2. `Analyzer` - 63 edges
3. `Project` - 58 edges
4. `walker` - 51 edges
5. `File` - 42 edges
6. `walker` - 42 edges
7. `analyzePython()` - 37 edges
8. `analyzeGo()` - 35 edges
9. `goProject()` - 35 edges
10. `GenerateWith()` - 35 edges

## Surprising Connections (you probably didn't know these)
- `parse()` --calls--> `value`  [INFERRED]
  cmd/cloudgear/main.go → internal/analyze/pyfront/fold.go
- `retried()` --calls--> `run()`  [INFERRED]
  internal/drivers/gcp/functions.go → cmd/cloudgear/main.go
- `frontendFor()` --references--> `Frontend`  [EXTRACTED]
  cmd/cloudgear/main.go → internal/analyze/frontend.go
- `Build()` --calls--> `run()`  [INFERRED]
  internal/gobuild/gobuild.go → cmd/cloudgear/main.go
- `runGenerate()` --calls--> `GenerateWith()`  [EXTRACTED]
  cmd/cloudgear/main.go → internal/generate/generate.go

## Import Cycles
- None detected.

## Communities (32 total, 5 thin omitted)

### Community 0 - "edge.go"
Cohesion: 0.08
Nodes (43): API, CDN, CDNDecl, CertDecl, Certificate, Dns, DNSDecl, edgeValidator (+35 more)

### Community 1 - "Node"
Cohesion: 0.15
Nodes (8): enclosingClass(), envEscape(), firstParam(), implicitPrefix(), isPureStd(), BlobUse, Node, walker

### Community 2 - "testing.T"
Cohesion: 0.06
Nodes (116): TestFrontendForPicksTheLanguageByExtension(), frontendFor(), TestBlobOperationsMatchThePackage(), gcpGoProject(), gcpGoSource(), gcpPyProject(), TestCheckGCPSourceZipMarker(), TestGoOnGCPDefaultsTheRuntimeAndEntryPoint() (+108 more)

### Community 3 - "File"
Cohesion: 0.06
Nodes (39): Artifact, bindKey, Blob, BlobUse, Decl, declKind, EnvUse, EnvVar (+31 more)

### Community 4 - "functionDriver"
Cohesion: 0.19
Nodes (6): functionDriver, inspected, operation, grantsJSON(), previousGrants(), retried()

### Community 5 - ".foldNode"
Cohesion: 0.33
Nodes (5): errNotConstOr(), newBudget(), stringValue(), unescape(), value

### Community 6 - "gobuild_test.go"
Cohesion: 0.16
Nodes (30): options, main(), parse(), run(), runGenerate(), call, Runner, Spec (+22 more)

### Community 7 - "Root"
Cohesion: 0.13
Nodes (13): Root, Module, checkGCPSourceZip(), checkMarkerEntry(), checkTree(), exists(), ReadModule(), readModuleAt() (+5 more)

### Community 8 - "Open"
Cohesion: 0.13
Nodes (20): Foreign, Python, Option, architectureIn(), DeclaredArchitecture(), ProjectName(), Open(), TestAnAbsoluteLinkInsideTheRootIsRefusedAndNamed() (+12 more)

### Community 9 - "github.com/elaous/cloudgear/cli/internal/analyze/tsfront.Node"
Cohesion: 0.05
Nodes (37): accessFound, Analyzer, certResolver, Policy, PolicyDecl, Schedule, scheduledMethod, storePolicy (+29 more)

### Community 10 - "functions.go"
Cohesion: 0.11
Nodes (6): FunctionDeps, grantsFailed, operationFailed, jsonStringOf(), newFunctionDriver(), serviceAccountIdFor()

### Community 11 - "Frontend"
Cohesion: 0.21
Nodes (4): Frontend, Go, ProjectName(), projectName()

### Community 12 - "foreignmodel.go"
Cohesion: 0.22
Nodes (16): foreignBlob, foreignBlobUse, foreignEvent, foreignRoute, foreignSchedule, foreignSecretStore, foreignSecretUse, foreignSetup (+8 more)

### Community 13 - "Model"
Cohesion: 0.28
Nodes (10): Input, Model, foreignFunction(), foreignNameOf(), checkGCPForeign(), gcpRuntimeList(), gcpSourceSettings(), goFunction() (+2 more)

### Community 14 - "node.go"
Cohesion: 0.18
Nodes (7): convert(), firstSyntaxError(), parseSource(), position(), budget, syntaxError, Unsupported

### Community 15 - "main.go"
Cohesion: 0.09
Nodes (18): ArtifactBuild, EnvUse, EnvVar, SourceRef, Use, limited, Unsupported, mailAddressDomain() (+10 more)

### Community 17 - "Project"
Cohesion: 0.24
Nodes (5): unsupported(), isNone(), args, newCall, Project

### Community 19 - "site/validate.go"
Cohesion: 0.07
Nodes (33): BlobDecl, Cache, CacheDecl, CacheRuleDecl, CorsRuleDecl, Instance, InstanceDecl, NetworkDecl (+25 more)

### Community 20 - "Binding"
Cohesion: 0.17
Nodes (10): firstIdentifier(), inStore(), isLiteral(), isLoad(), isScopeNode(), Binding, bindKind, Ref (+2 more)

### Community 21 - "pyfront/load.go"
Cohesion: 0.19
Nodes (11): checkForbiddenImport(), dottedText(), forbiddenDotted(), Load(), parentName(), recoverTo(), refFor(), newSpend() (+3 more)

### Community 23 - "functions_source_test.go"
Cohesion: 0.17
Nodes (12): sourceEntry(), TestNodeFunctionStillBuildsIndexModuleWithHandlerEntryPoint(), TestSourceFunctionIsRefusedBeforeAnyCallWhenRuntimeOrEntryPointIsInvalid(), TestSourceFunctionUpdatePatchesAChangedEntryPoint(), TestSourceFunctionUploadsTheZipAsItIsWithItsRuntimeAndEntryPoint(), sourceConfig(), TestCloudFunctionRefusesAnArchitecture(), TestCloudFunctionScriptBundleIsStillAccepted() (+4 more)

### Community 24 - "pyfront/read.go"
Cohesion: 0.22
Nodes (8): Artifact, Blob, Event, Route, Router, Schedule, SecretStore, Setup

### Community 25 - "pyfront/scan.go"
Cohesion: 0.18
Nodes (7): addUnique(), localFunc(), sortedKeys(), EnvUse, EnvVar, pathVar, SecretUse

### Community 56 - "desired.go"
Cohesion: 0.10
Nodes (29): buildSettings(), TestMailerBlockDecodesWithTokenAndRegion(), attachedSpec(), capability(), checkCloudFunctionSource(), databaseEnv(), DesiredEntries(), gcpSourceRuntimeList() (+21 more)

### Community 68 - "generate.go"
Cohesion: 0.09
Nodes (33): Option, BundleSpec, carriedOrigins, Options, Result, sameOptions(), fitName(), runtimeOf() (+25 more)

### Community 79 - "main_test.go"
Cohesion: 0.20
Nodes (20): golden, result, resolvedVersion(), build(), compare(), loadGoldens(), runCLI(), stateCaseName() (+12 more)

### Community 88 - "cron.go"
Cohesion: 0.17
Nodes (16): CronDecl, ScheduleDecl, cronField, Declined, checkEventBridgeCron(), mapCron(), normalizeCron(), cronFieldValue() (+8 more)

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/cli`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 84 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **5 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Node` connect `Node` to `.foldNode`, `node.go`, `Project`, `Binding`, `pyfront/load.go`, `pyfront/read.go`, `pyfront/scan.go`?**
  _High betweenness centrality (0.052) - this node is a cross-community bridge._
- **What connects `github.com/elaous/cloudgear/cli` to the rest of the system?**
  _1 weakly-connected nodes found - possible missing edges._
- **Should `edge.go` be split into smaller, more focused modules?**
  _Cohesion score 0.07759562841530054 - nodes in this community are weakly interconnected._
- **Why does `Model` connect `Model` to `edge.go`, `testing.T`, `github.com/elaous/cloudgear/cli/internal/analyze/tsfront.Node`, `foreignmodel.go`, `.addResource`, `site/validate.go`?**
  _High betweenness centrality (0.042) - this node is a cross-community bridge._
- **Should `testing.T` be split into smaller, more focused modules?**
  _Cohesion score 0.05523415977961432 - nodes in this community are weakly interconnected._
- **Why does `Project` connect `Project` to `Node`, `.foldNode`, `Root`, `node.go`, `Binding`, `pyfront/load.go`, `pyfront/read.go`, `pyfront/scan.go`?**
  _High betweenness centrality (0.040) - this node is a cross-community bridge._
- **Should `File` be split into smaller, more focused modules?**
  _Cohesion score 0.06467181467181467 - nodes in this community are weakly interconnected._