# Graph Report - cli  (2026-12-23)

## Corpus Check
- 345 files · ~353,485 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 8 file(s) not represented in the graph (top: .cdn 2, .prototxt 2, .warnings 2)

## Summary
- 3259 nodes · 11848 edges · 107 communities (80 shown, 27 thin omitted)
- Extraction: 78% EXTRACTED · 22% INFERRED · 0% AMBIGUOUS · INFERRED: 2622 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `248a2612`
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
- confine.Root
- Open
- Analyzer
- go_pkg_strings
- options.go
- foreignmodel.go
- State
- node.go
- analyze.go
- DesiredEntry
- s3_test.go
- network.go
- Binding
- .foldNode
- github.com/elaous/cloudgear/cli
- github.com/aws/aws-sdk-go-v2/service/iam.Options
- secrets_test.go
- edge_test.go
- sitesync.go
- github.com/elaous/cloudgear/cli/internal/state.Entry
- golang_test.go
- callgraph.go
- index_test.go
- RecordType
- github.com/aws/aws-sdk-go-v2/service/s3.Options
- cloudfront.go
- .CreateEventBus
- DesiredEntries
- NewProject
- .resolve
- .readCronDecl
- Encode
- Project
- github.com/aws/aws-sdk-go-v2/service/lambda.Options
- Model
- Python
- testing.T
- github.com/elaous/cloudgear/cli/internal/jsonx.Value
- Node
- .analyze
- main.go
- Node
- checkGCPSourceZip
- config/validate.go
- Project
- CloudFrontAPI
- Node
- Expand
- Config
- .typeOf
- .ChildByField
- Function
- Node
- Node
- .NamedChildren
- graph/graph.go
- config.pb.go
- Function
- Api
- .Text
- generateWith
- Config
- google.golang.org/protobuf/runtime/protoimpl.MessageState
- .functionFor
- message
- Dns
- Dns
- S3Store
- KV
- google.golang.org/protobuf/runtime/protoimpl.UnknownFields
- gcp/index.go
- main_test.go
- google.golang.org/protobuf/reflect/protoreflect.Message
- Parse
- analyzeFiles
- tags.go
- file_cloudgear_config_v1_config_proto_rawDescGZIP
- run
- Mailer
- .Lock
- cron.go
- SecretBinding
- Field
- tomlReader
- Resource
- .mirror
- SecretRef
- Value
- .accessIdentity
- Source
- Set
- debuglog.go
- .validate
- Group
- BusDecl
- SecretRef
- grantsFailed
- shownError
- recordingStore

## God Nodes (most connected - your core abstractions)
1. `Node` - 186 edges
2. `Project` - 160 edges
3. `Analyzer` - 137 edges
4. `Node` - 108 edges
5. `Model` - 66 edges
6. `fakeCloud` - 61 edges
7. `walker` - 58 edges
8. `Project` - 58 edges
9. `walker` - 52 edges
10. `Function` - 42 edges

## Surprising Connections (you probably didn't know these)
- `parse()` --calls--> `value`  [INFERRED]
  cmd/cloudgear/main.go → internal/analyze/pyfront/fold.go
- `retried()` --calls--> `run()`  [INFERRED]
  internal/drivers/gcp/functions.go → cmd/cloudgear/main.go
- `InBatches()` --calls--> `run()`  [INFERRED]
  internal/drivers/sitesync/sitesync.go → cmd/cloudgear/main.go
- `Build()` --calls--> `run()`  [INFERRED]
  internal/gobuild/gobuild.go → cmd/cloudgear/main.go
- `TestEnvFileGuard()` --calls--> `run()`  [INFERRED]
  internal/secrets/secrets_test.go → cmd/cloudgear/main.go

## Import Cycles
- None detected.

## Communities (107 total, 27 thin omitted)

### Community 0 - "edge.go"
Cohesion: 0.09
Nodes (38): API, CDN, Certificate, Dns, DNSDecl, edgeValidator, RouterCDNDecl, awsCert() (+30 more)

### Community 1 - "Node"
Cohesion: 0.10
Nodes (16): shorten(), ownerOf(), addUnique(), enclosingClass(), envEscape(), firstParam(), implicitPrefix(), isPureStd() (+8 more)

### Community 2 - "testing.T"
Cohesion: 0.08
Nodes (62): TestPythonLoopDetection(), gcpPyProject(), TestPythonOnGCPDefaultsAndWarnsWhenHandlerIsNotBound(), TestPythonOnGCPIsAForeignSourceFunction(), TestPythonOnGCPRefusals(), TestPythonOnGCPWarnsOnlyWhenTheSetupFileIsMainPy(), NewPython(), analyzePython() (+54 more)

### Community 3 - "File"
Cohesion: 0.05
Nodes (44): Artifact, bindKey, Blob, BlobUse, Decl, declKind, EnvUse, EnvVar (+36 more)

### Community 4 - "functionDriver"
Cohesion: 0.17
Nodes (7): FunctionDeps, functionDriver, inspected, operation, buildSettings(), previousGrants(), retried()

### Community 6 - "gobuild_test.go"
Cohesion: 0.23
Nodes (25): call, Runner, Spec, Build(), Exec(), GOARCH(), physicalDirInside(), fake() (+17 more)

### Community 7 - "confine.Root"
Cohesion: 0.22
Nodes (5): Module, checkTree(), exists(), ReadModule(), readModuleAt()

### Community 8 - "Open"
Cohesion: 0.11
Nodes (17): architectureIn(), DeclaredArchitecture(), ProjectName(), ProjectName(), Open(), TestAnAbsoluteLinkInsideTheRootIsRefusedAndNamed(), TestReadDirIsSortedByName(), TestReadsInsideAndRejectsLinksOutside() (+9 more)

### Community 9 - "Analyzer"
Cohesion: 0.11
Nodes (13): accessFound, Analyzer, CertDecl, certResolver, Zone, arguments(), firstUnits(), walkChain() (+5 more)

### Community 10 - "go_pkg_strings"
Cohesion: 0.16
Nodes (10): operationFailed, databaseEnv(), sortedCopy(), utf16Less(), BlobStoreOf(), CheckProvider(), databaseVariable, Unsupported (+2 more)

### Community 11 - "options.go"
Cohesion: 0.11
Nodes (35): cacheControlRules(), corsRules(), gcsCorsRules(), idList(), inRange(), integerBetween(), jsonStrings(), matchesPattern() (+27 more)

### Community 12 - "foreignmodel.go"
Cohesion: 0.15
Nodes (19): foreignBlob, foreignBlobUse, foreignEvent, foreignRoute, foreignSchedule, foreignSecretStore, foreignSecretUse, foreignSetup (+11 more)

### Community 13 - "State"
Cohesion: 0.20
Nodes (10): ask(), assertNoUnsavedState(), findUnsavedStates(), printDeployed(), runApply(), saver(), shown(), uniqueUnsavedFile() (+2 more)

### Community 14 - "node.go"
Cohesion: 0.22
Nodes (6): convert(), firstSyntaxError(), parseSource(), budget, syntaxError, Unsupported

### Community 16 - "analyze.go"
Cohesion: 0.08
Nodes (25): IncludeFile, JwtSettings, Policy, Route, routeSettings, Unsupported, BundleSpec, compiledExtension() (+17 more)

### Community 17 - "DesiredEntry"
Cohesion: 0.09
Nodes (20): cdnBehavior, cdnSpec, clients, cloudFrontDriver, fakeContext, s3Driver, contains(), load() (+12 more)

### Community 18 - "s3_test.go"
Cohesion: 0.14
Nodes (41): TestS3AdoptIsNilWhenTheBucketIsMissing(), TestS3AdoptSaysWhenTheBucketIsNotReadable(), apiErr(), awsString(), newHarness(), obj(), bucketEntry(), bucketState() (+33 more)

### Community 19 - "network.go"
Cohesion: 0.12
Nodes (17): Cache, CacheDecl, CacheRuleDecl, CorsRuleDecl, Instance, InstanceDecl, Mailer, MailerDecl (+9 more)

### Community 20 - "Binding"
Cohesion: 0.10
Nodes (16): firstIdentifier(), isLiteral(), isScopeNode(), Artifact, Binding, bindKind, Blob, Event (+8 more)

### Community 21 - ".foldNode"
Cohesion: 0.31
Nodes (5): errNotConstOr(), stringValue(), unescape(), Schedule, value

### Community 24 - "secrets_test.go"
Cohesion: 0.13
Nodes (34): CheckEnvFileIgnored(), CheckEnvironment(), Groups(), Region(), Status(), basic(), binding(), put() (+26 more)

### Community 25 - "edge_test.go"
Cohesion: 0.06
Nodes (80): harness, noWrites(), TestCertificateAdoptIsNilWithoutAMatchAndRecordsADifferentKey(), TestCertificateAdoptPicksTheIssuedOneThatExpiresLast(), TestLambdaAdoptExportsTheRolePolicies(), TestLambdaAdoptIsNilWhenTheFunctionIsMissing(), TestLambdaAdoptRefusesAContainerImage(), TestLambdaAdoptRefusesAnARNOfAnotherFunction() (+72 more)

### Community 26 - "sitesync.go"
Cohesion: 0.08
Nodes (32): gcsDriver, gcsTarget, accessPrevention(), corsOf(), locationOf(), manifestOutputs(), sameJSON(), siteMetadata() (+24 more)

### Community 27 - "github.com/elaous/cloudgear/cli/internal/state.Entry"
Cohesion: 0.20
Nodes (10): differences(), optionString(), outputsOf(), outputString(), wantedOf(), client, database, Deps (+2 more)

### Community 28 - "golang_test.go"
Cohesion: 0.11
Nodes (50): TestGoLoopDetection(), gcpGoProject(), gcpGoSource(), TestGoOnGCPDefaultsTheRuntimeAndEntryPoint(), TestGoOnGCPIsAForeignSourceFunction(), TestGoOnGCPRefusals(), TestGoRuntimeAndEntryPointNeedProviderGCP(), NewGo() (+42 more)

### Community 29 - "callgraph.go"
Cohesion: 0.21
Nodes (13): Call, Graph, pair, siteRecord, cyclic(), nodes(), sortPositions(), splitPosition() (+5 more)

### Community 30 - "index_test.go"
Cohesion: 0.13
Nodes (28): stubDriver, getenv(), APIKey(), init(), NewDrivers(), desired(), newFake(), outputsMap() (+20 more)

### Community 31 - "RecordType"
Cohesion: 0.05
Nodes (31): fakeDNS, Driver, fakeRoute53, gandiDriver, Options, Record, RecordType, route53API (+23 more)

### Community 32 - "github.com/aws/aws-sdk-go-v2/service/s3.Options"
Cohesion: 0.05
Nodes (3): BucketPolicyAPI, S3API, checkBucketAbsent()

### Community 33 - "cloudfront.go"
Cohesion: 0.08
Nodes (23): attachedBehavior, attachedOrigin, distributionInputs, functionOrigin, jsonMap, Factory, vercelCase, allowedMethods() (+15 more)

### Community 35 - "DesiredEntries"
Cohesion: 0.15
Nodes (22): Decode(), TestMailerBlockDecodesWithTokenAndRegion(), TestMailerIsDeclaredAndPermitted(), TestManagedZoneIsPlannedBeforeItsIdentity(), TestZoneDeclaredTwiceIsOneBlockAndUnflaggedDeclarationsJoinIt(), DesiredEntries(), idOf(), localeCompare() (+14 more)

### Community 36 - "NewProject"
Cohesion: 0.07
Nodes (38): StoreCall, TestFrontendForPicksTheLanguageByExtension(), frontendFor(), summarize(), TestAmbientMergesAreNotRead(), TestAugmentedGenericInterfacesAreNotRead(), TestGenericsInNamespacesAreNotRead(), TestLibraryGenericTypesStayUnread() (+30 more)

### Community 37 - ".resolve"
Cohesion: 0.19
Nodes (5): PolicyDecl, resolved, envName(), envReferenceText(), assertPolicyName()

### Community 38 - ".readCronDecl"
Cohesion: 0.22
Nodes (6): CronDecl, Schedule, ScheduleDecl, addSchedules(), cronTagged(), sameSchedule()

### Community 39 - "Encode"
Cohesion: 0.15
Nodes (14): Options, Result, TestGoProjectNameComesFromTheModuleRootForASubdirectoryEntry(), dedupe(), Generate(), GenerateWith(), secretWithAll(), TestOpenRouteWarnsAndNamesItsFunction() (+6 more)

### Community 40 - "Project"
Cohesion: 0.14
Nodes (17): newBudget(), checkForbiddenImport(), dottedText(), forbiddenDotted(), Load(), parentName(), recoverTo(), refFor() (+9 more)

### Community 42 - "Model"
Cohesion: 0.09
Nodes (10): Bus, EventTrigger, Foreign, Function, Model, SourceRef, Use, addEvents() (+2 more)

### Community 44 - "testing.T"
Cohesion: 0.04
Nodes (80): TestUsageListsEveryParsedOption(), TestBlobOperationsMatchThePackage(), TestLoadStopsAtTheDeadline(), FunctionLikes(), TestAliasesOfLibraryTypesStayQuiet(), TestAssertedPartialObjectsCanStandForLibraryInterfaces(), TestCallableLibraryInterfacesStayQuiet(), TestCallableLibraryWrappersAreMarked() (+72 more)

### Community 45 - "github.com/elaous/cloudgear/cli/internal/jsonx.Value"
Cohesion: 0.13
Nodes (17): assertPolicyDocument(), filled(), finiteJSON(), jsTruthy(), jsUnits(), stringsValue(), exportTargets(), resolveExports() (+9 more)

### Community 46 - "Node"
Cohesion: 0.21
Nodes (8): TestStringAnnotationParsingStopsAtTheDeadline(), calleeName(), firstOfType(), inLoop(), isIterationCallback(), inStore(), isLoad(), Node

### Community 47 - ".analyze"
Cohesion: 0.21
Nodes (8): Go, Input, foreignNameOf(), gcpRuntimeList(), gcpSourceSettings(), goFunction(), readGo(), pyFunction()

### Community 48 - "main.go"
Cohesion: 0.23
Nodes (14): EnvUse, EnvVar, adder, BlobAccesses(), mailAddressDomain(), onDomain(), broadStatements(), bucketWildcard() (+6 more)

### Community 49 - "Node"
Cohesion: 0.11
Nodes (21): buildKind, CDNDecl, Store, tallies, tally, accessorDecorated(), builds(), decorated() (+13 more)

### Community 50 - "checkGCPSourceZip"
Cohesion: 0.25
Nodes (9): checkGCPSourceZip(), checkMarkerEntry(), TestCheckGCPSourceZipMarker(), writeEntriesZip(), checkGCPGoZip(), checkGoZip(), checkZip(), TestGoZipLimits() (+1 more)

### Community 51 - "config/validate.go"
Cohesion: 0.39
Nodes (7): checkSecretPath(), allDots(), AssertS3BucketName(), assertS3BucketName(), assertSecretName(), parseSecretPath(), validName()

### Community 52 - "Project"
Cohesion: 0.09
Nodes (14): traceableExport(), collectAmbient(), findUp(), matchPattern(), packageName(), sortedPatterns(), closureEntry, implementationKey (+6 more)

### Community 54 - "Node"
Cohesion: 0.12
Nodes (12): asserted(), annotatedType(), assertedType(), isConstructorRead(), isConstructorSide(), onlyProcessEnv(), pathSegments(), primitiveType() (+4 more)

### Community 55 - "Expand"
Cohesion: 0.07
Nodes (42): behavior, origin, Result, hostPair, providerRegion, block(), insert(), originsOf() (+34 more)

### Community 56 - "Config"
Cohesion: 0.14
Nodes (21): Config, DNSZone, attachedSpec(), capability(), globMatches(), m(), obj(), optionsMember() (+13 more)

### Community 57 - ".typeOf"
Cohesion: 0.13
Nodes (13): aliasLiteral(), destructuredKey(), keyName(), mappedShape(), memberKey(), overloaded(), returnText(), sameShape() (+5 more)

### Community 58 - ".ChildByField"
Cohesion: 0.09
Nodes (16): declaredNameOf(), functionNode(), moduleSpecifiers(), declFunction(), extendsOf(), plainLiteral(), bind(), insideNamespace() (+8 more)

### Community 60 - "Node"
Cohesion: 0.15
Nodes (16): AllFunctionLikes(), declaresRouter(), isEnvAccess(), isGuardBranch(), isOptionalRead(), isWrite(), lineOf(), operatorOf() (+8 more)

### Community 61 - "Node"
Cohesion: 0.14
Nodes (10): memberName(), staticMember(), holdsData(), ownerNames(), parameterProperties(), plainLiteral(), privateMember(), classShape (+2 more)

### Community 62 - ".NamedChildren"
Cohesion: 0.13
Nodes (10): BlobDecl, Option, Resource, propName(), sameOptions(), hasProperty(), zipHeader(), lookup() (+2 more)

### Community 63 - "graph/graph.go"
Cohesion: 0.15
Nodes (28): Edge, Graph, Kind, Node, placed, Style, drawEdge(), drawLegend() (+20 more)

### Community 64 - "config.pb.go"
Cohesion: 0.09
Nodes (8): file_cloudgear_config_v1_config_proto_init(), init(), file_cloudgear_v1_dns_proto_init(), init(), Env, Env_Value, Env_ValueFrom, isEnv_Source

### Community 65 - "Function"
Cohesion: 0.11
Nodes (21): fakeBundles, File, Reader, Bundle, Env, EventTrigger, Function, Permission (+13 more)

### Community 67 - ".Text"
Cohesion: 0.14
Nodes (5): pathCall, SecretBinding, secretPath, secretStore, literalText()

### Community 68 - "generateWith"
Cohesion: 0.10
Nodes (19): Frontend, TestFitName(), fitName(), serviceAccountIdFor(), TestLoopNoticesNameEachCallInALoop(), runtimeOf(), blobEnvVar(), cacheEnvVar() (+11 more)

### Community 70 - "google.golang.org/protobuf/runtime/protoimpl.MessageState"
Cohesion: 0.09
Nodes (3): AttachedBehavior, EventTrigger, QuerySchedule

### Community 71 - ".functionFor"
Cohesion: 0.13
Nodes (14): eventMethod, scheduledMethod, storePolicy, plainMethod(), addUnique(), memberNameOf(), sortUTF16(), utf16Less() (+6 more)

### Community 72 - "message"
Cohesion: 0.25
Nodes (5): decoder, message, jsonObject(), options(), text()

### Community 73 - "Dns"
Cohesion: 0.10
Nodes (3): file_cloudgear_v1_dns_proto_rawDescGZIP(), Dns, DnsProvider

### Community 75 - "S3Store"
Cohesion: 0.20
Nodes (4): openS3Store(), NewS3Store(), S3Options, S3Store

### Community 76 - "KV"
Cohesion: 0.13
Nodes (18): API, AttachedBehavior, AttachedOrigin, CDN, Certificate, DNS, KV, Mailer (+10 more)

### Community 78 - "gcp/index.go"
Cohesion: 0.20
Nodes (11): Deps, Tag, newFunctionDriver(), allowedTagRune(), baseTags(), cleanLabel(), Drivers(), jsLower() (+3 more)

### Community 79 - "main_test.go"
Cohesion: 0.17
Nodes (23): golden, result, resolvedVersion(), build(), compare(), loadGoldens(), runCLI(), stateCaseName() (+15 more)

### Community 81 - "Parse"
Cohesion: 0.17
Nodes (16): isOne(), jsDisplay(), Load(), Parse(), Save(), Serialize(), stringField(), read() (+8 more)

### Community 82 - "analyzeFiles"
Cohesion: 0.29
Nodes (16): analyzeFiles(), TestResultsAndClassBasesAreNeverHalfRead(), usedResources(), TestCallsOnValuesOfAKnownClass(), TestCallsReachImplementationsAndOverrides(), TestCircularTypeofDoesNotCrash(), TestDataMembersAreNotExpanded(), TestErrorSubclassesAreNotSubclassesOfEverything() (+8 more)

### Community 83 - "tags.go"
Cohesion: 0.18
Nodes (12): Tag, Tagger, TagInput, Tags, TestBaseTagsOrderAndValues(), TestBaseTagsRejects(), TestTaggerAddsResource(), TestTagValueSanitizes() (+4 more)

### Community 85 - "run"
Cohesion: 0.19
Nodes (14): options, driverEnv(), gitUserName(), parseExtraTags(), main(), parse(), run(), runGenerate() (+6 more)

### Community 87 - ".Lock"
Cohesion: 0.21
Nodes (9): defaultHolder(), DescribeLock(), newID(), parseLockInfo(), truncateUTF16(), heldLock, LockInfo, LockRequest (+1 more)

### Community 88 - "cron.go"
Cohesion: 0.23
Nodes (14): cronField, Declined, checkEventBridgeCron(), mapCron(), normalizeCron(), cronFieldValue(), expandDaysOfWeek(), isASCII() (+6 more)

### Community 90 - "Field"
Cohesion: 0.24
Nodes (13): carriedOrigins, dnsFields(), edgeFields(), msg(), num(), previousAttached(), rawToAnalyzerText(), resourceMsg() (+5 more)

### Community 93 - ".mirror"
Cohesion: 0.26
Nodes (5): entryCount(), exists(), readLocal(), sameState(), sha256Hex()

### Community 95 - "Value"
Cohesion: 0.18
Nodes (5): truthy(), Bool, Number, String, Value

### Community 98 - "Set"
Cohesion: 0.40
Nodes (6): Set(), keysOf(), set(), SetOptions, SetResult, Written

### Community 99 - "debuglog.go"
Cohesion: 0.60
Nodes (3): Enabled(), Stderr(), Writer()

### Community 100 - ".validate"
Cohesion: 0.50
Nodes (3): TriggerDecl, assertEventSource(), assertEventType()

### Community 103 - "SecretRef"
Cohesion: 0.67
Nodes (3): SecretBinding, SecretRef, secretBinding()

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/cli`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 405 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **27 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Project` connect `Project` to `.accessIdentity`, `.Text`, `NewProject`, `.resolve`, `Encode`, `.functionFor`, `Analyzer`, `Python`, `main.go`, `analyze.go`, `Node`, `.typeOf`, `.ChildByField`, `Node`, `Node`?**
  _High betweenness centrality (0.063) - this node is a cross-community bridge._
- **What connects `github.com/elaous/cloudgear/cli` to the rest of the system?**
  _1 weakly-connected nodes found - possible missing edges._
- **Should `edge.go` be split into smaller, more focused modules?**
  _Cohesion score 0.08503401360544217 - nodes in this community are weakly interconnected._
- **Why does `Analyzer` connect `Analyzer` to `.Text`, `.resolve`, `.readCronDecl`, `.functionFor`, `Model`, `analyze.go`, `Node`, `network.go`, `Project`, `.ChildByField`, `.NamedChildren`?**
  _High betweenness centrality (0.050) - this node is a cross-community bridge._
- **Should `Node` be split into smaller, more focused modules?**
  _Cohesion score 0.1005260081823495 - nodes in this community are weakly interconnected._
- **Why does `fakeCloud` connect `fakeCloud` to `github.com/aws/aws-sdk-go-v2/service/s3.Options`, `cloudfront.go`, `.CreateEventBus`, `github.com/aws/aws-sdk-go-v2/service/lambda.Options`, `github.com/aws/aws-sdk-go-v2/service/iam.Options`, `edge_test.go`, `sitesync.go`?**
  _High betweenness centrality (0.042) - this node is a cross-community bridge._
- **Should `testing.T` be split into smaller, more focused modules?**
  _Cohesion score 0.08035714285714286 - nodes in this community are weakly interconnected._