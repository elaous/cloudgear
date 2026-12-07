# Graph Report - cli  (2026-12-07)

## Corpus Check
- 274 files · ~254,749 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 7 file(s) not represented in the graph (top: .cdn 2, .prototxt 2, .warnings 2)

## Summary
- 185 nodes · 405 edges · 8 communities (7 shown, 1 thin omitted)
- Extraction: 94% EXTRACTED · 6% INFERRED · 0% AMBIGUOUS · INFERRED: 25 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `8229b067`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- config/validate.go
- github.com/elaous/cloudgear/cli/internal/analyze/tsfront.Node
- main.go
- site/validate.go
- refused
- main_test.go
- schedule.go
- edge.go

## God Nodes (most connected - your core abstractions)
1. `Analyzer` - 20 edges
2. `build()` - 10 edges
3. `runCLI()` - 9 edges
4. `loadGoldens()` - 9 edges
5. `Schedule` - 9 edges
6. `compare()` - 8 edges
7. `TestStateErrorsMatchTheRecordedOutput()` - 8 edges
8. `newDNS()` - 8 edges
9. `refused` - 6 edges
10. `TestGenerateMatchesTheRecordedOutput()` - 6 edges

## Surprising Connections (you probably didn't know these)
- `TestResolvedVersionDefaultsToDev()` --calls--> `resolvedVersion()`  [INFERRED]
  cmd/cloudgear/main_test.go → cmd/cloudgear/main.go
- `TestResolvedVersionKeepsInjectedValue()` --calls--> `resolvedVersion()`  [INFERRED]
  cmd/cloudgear/main_test.go → cmd/cloudgear/main.go
- `Mailer` --references--> `Dns`  [EXTRACTED]
  internal/analyze/mailers.go → internal/analyze/edge.go
- `normalizeCron()` --calls--> `Normalize()`  [EXTRACTED]
  internal/analyze/schedule.go → internal/cron/cron.go
- `checkEventBridgeCron()` --calls--> `ToEventBridge()`  [EXTRACTED]
  internal/analyze/schedule.go → internal/cron/cron.go

## Import Cycles
- None detected.

## Communities (8 total, 1 thin omitted)

### Community 0 - "config/validate.go"
Cohesion: 0.15
Nodes (11): mailAddressDomain(), onDomain(), allDots(), AssertS3BucketName(), assertS3BucketName(), assertSecretName(), parseSecretPath(), validName() (+3 more)

### Community 9 - "github.com/elaous/cloudgear/cli/internal/analyze/tsfront.Node"
Cohesion: 0.18
Nodes (7): Analyzer, Schedule, scheduledMethod, chainRoot(), hasProperty(), isClassNew(), cronTagged()

### Community 15 - "main.go"
Cohesion: 0.11
Nodes (7): options, frontendFor(), main(), parse(), run(), runGenerate(), TestBlobOperationsMatchThePackage()

### Community 56 - "site/validate.go"
Cohesion: 0.21
Nodes (13): AssertCorsRules(), assertGlobs(), AssertSiteFiles(), assertStrings(), AssertWebSiteDocuments(), hasWhitespace(), isOrigin(), jsWhitespace() (+5 more)

### Community 79 - "main_test.go"
Cohesion: 0.20
Nodes (20): golden, result, resolvedVersion(), build(), compare(), loadGoldens(), runCLI(), stateCaseName() (+12 more)

### Community 88 - "schedule.go"
Cohesion: 0.13
Nodes (18): CronDecl, ScheduleDecl, cronField, Declined, addSchedules(), checkEventBridgeCron(), mapCron(), normalizeCron() (+10 more)

### Community 110 - "edge.go"
Cohesion: 0.13
Nodes (19): API, CDN, Certificate, Dns, Mailer, Zone, asciiOnly(), behaviorCount() (+11 more)

## Knowledge Gaps
- **1 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `refused` connect `refused` to `main.go`?**
  _High betweenness centrality (0.095) - this node is a cross-community bridge._
- **Should `config/validate.go` be split into smaller, more focused modules?**
  _Cohesion score 0.14736842105263157 - nodes in this community are weakly interconnected._
- **Why does `Schedule` connect `github.com/elaous/cloudgear/cli/internal/analyze/tsfront.Node` to `schedule.go`?**
  _High betweenness centrality (0.038) - this node is a cross-community bridge._
- **Should `main.go` be split into smaller, more focused modules?**
  _Cohesion score 0.10666666666666667 - nodes in this community are weakly interconnected._
- **Why does `isClassNew()` connect `github.com/elaous/cloudgear/cli/internal/analyze/tsfront.Node` to `edge.go`, `main.go`?**
  _High betweenness centrality (0.029) - this node is a cross-community bridge._
- **Should `schedule.go` be split into smaller, more focused modules?**
  _Cohesion score 0.12561576354679804 - nodes in this community are weakly interconnected._
- **Should `edge.go` be split into smaller, more focused modules?**
  _Cohesion score 0.12615384615384614 - nodes in this community are weakly interconnected._