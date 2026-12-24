# Graph Report - cli  (2026-12-24)

## Corpus Check
- 350 files · ~360,294 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 8 file(s) not represented in the graph (top: .cdn 2, .prototxt 2, .warnings 2)

## Summary
- 3384 nodes · 12484 edges · 110 communities (83 shown, 27 thin omitted)
- Extraction: 78% EXTRACTED · 22% INFERRED · 0% AMBIGUOUS · INFERRED: 2744 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `ea66c645`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Option
- Node
- python_test.go
- walker
- github.com/elaous/cloudgear/cli/internal/jsonx.Object
- fakeCloud
- gobuild_test.go
- confine.Root
- Open
- .Analyze
- functions.go
- options.go
- foreignmodel.go
- apigateway_test.go
- pyfront/node.go
- Unsupported
- .converge
- s3_test.go
- decl_test.go
- Binding
- .foldNode
- github.com/elaous/cloudgear/cli
- github.com/aws/aws-sdk-go-v2/service/iam.Options
- secrets_test.go
- edgeHarness
- sitesync_test.go
- .Update
- golang_test.go
- Graph
- index_test.go
- RecordType
- github.com/aws/aws-sdk-go-v2/service/s3.Options
- edge_test.go
- github.com/aws/aws-sdk-go-v2/service/eventbridge.Options
- Project
- NewProject
- .pos
- .readRoutes
- webhook_test.go
- Project
- github.com/aws/aws-sdk-go-v2/service/lambda.Options
- Model
- gofront/load.go
- testing.T
- github.com/elaous/cloudgear/cli/internal/jsonx.Value
- cloudfront.go
- frontend.go
- analyze.go
- Node
- outputsMap
- Analyzer
- Project
- CloudFrontAPI
- .NamedChildren
- config/load.go
- desired.go
- .typeOf
- File
- Function
- .ChildByField
- Node
- propName
- graph/graph.go
- config.pb.go
- types.go
- Api
- .literalToJSON
- generate.go
- Config
- google.golang.org/protobuf/runtime/protoimpl.MessageState
- .where
- message
- Dns
- Dns
- s3store.go
- capability.go
- google.golang.org/protobuf/runtime/protoimpl.UnknownFields
- gcp/index.go
- main_test.go
- google.golang.org/protobuf/reflect/protoreflect.Message
- pyfront/scan.go
- analyzeFiles
- tags.go
- file_cloudgear_config_v1_config_proto_rawDescGZIP
- go/ast.Expr
- Mailer
- .HasChildOfType
- cron.go
- SecretBinding
- wantCalls
- tomlReader
- Resource
- .Create
- SecretRef
- gofront/scan.go
- .accessIdentity
- Source
- analyze/edge.go
- debuglog.go
- certHarness
- instanceHarness
- BusDecl
- .classesOf
- grantsFailed
- siteMetadata
- context.Context
- .merge
- usageEdges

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
- `retried()` --calls--> `run()`  [INFERRED]
  internal/drivers/gcp/functions.go → cmd/cloudgear/main.go
- `parse()` --calls--> `value`  [INFERRED]
  cmd/cloudgear/main.go → internal/analyze/pyfront/fold.go
- `InBatches()` --calls--> `run()`  [INFERRED]
  internal/drivers/sitesync/sitesync.go → cmd/cloudgear/main.go
- `Build()` --calls--> `run()`  [INFERRED]
  internal/gobuild/gobuild.go → cmd/cloudgear/main.go
- `TestEnvFileGuard()` --calls--> `run()`  [INFERRED]
  internal/secrets/secrets_test.go → cmd/cloudgear/main.go

## Import Cycles
- None detected.

## Communities (110 total, 27 thin omitted)

### Community 0 - "Option"
Cohesion: 0.09
Nodes (30): API, BlobDecl, Cache, CacheDecl, CacheRuleDecl, CDN, CDNDecl, Certificate (+22 more)

### Community 1 - "Node"
Cohesion: 0.15
Nodes (12): calleeName(), firstOfType(), inLoop(), isIterationCallback(), ownerOf(), envEscape(), implicitPrefix(), isPureStd() (+4 more)

### Community 2 - "python_test.go"
Cohesion: 0.08
Nodes (61): gcpPyProject(), TestPythonOnGCPDefaultsAndWarnsWhenHandlerIsNotBound(), TestPythonOnGCPIsAForeignSourceFunction(), TestPythonOnGCPRefusals(), TestPythonOnGCPWarnsOnlyWhenTheSetupFileIsMainPy(), NewPython(), analyzePython(), itoa() (+53 more)

### Community 3 - "walker"
Cohesion: 0.18
Nodes (3): bindKey, BlobUse, walker

### Community 4 - "github.com/elaous/cloudgear/cli/internal/jsonx.Object"
Cohesion: 0.08
Nodes (22): fakeContext, FunctionDeps, functionDriver, gcsDriver, inspected, operation, text(), invokerFunctions() (+14 more)

### Community 6 - "gobuild_test.go"
Cohesion: 0.25
Nodes (24): call, Runner, Spec, Build(), Exec(), physicalDirInside(), fake(), needGo() (+16 more)

### Community 7 - "confine.Root"
Cohesion: 0.14
Nodes (11): Module, checkGCPSourceZip(), checkMarkerEntry(), checkTree(), exists(), ReadModule(), readModuleAt(), checkGCPGoZip() (+3 more)

### Community 8 - "Open"
Cohesion: 0.10
Nodes (22): Foreign, foreignFunction(), architectureIn(), DeclaredArchitecture(), TestGoZipLimits(), ProjectName(), Open(), TestAnAbsoluteLinkInsideTheRootIsRefusedAndNamed() (+14 more)

### Community 9 - ".Analyze"
Cohesion: 0.09
Nodes (12): InstanceDecl, OptionalNumber, PolicyDecl, decoratesSignature(), localeLess(), moduleSpecifiers(), projectBefore(), stringLiteral() (+4 more)

### Community 10 - "functions.go"
Cohesion: 0.13
Nodes (15): configList, operationFailed, sourceEntry(), TestNodeFunctionStillBuildsIndexModuleWithHandlerEntryPoint(), TestSourceFunctionIsRefusedBeforeAnyCallWhenRuntimeOrEntryPointIsInvalid(), TestSourceFunctionUpdatePatchesAChangedEntryPoint(), TestSourceFunctionUploadsTheZipAsItIsWithItsRuntimeAndEntryPoint(), functionEntry() (+7 more)

### Community 11 - "options.go"
Cohesion: 0.10
Nodes (36): assertIDs(), cacheControlRules(), corsRules(), gcsCorsRules(), idList(), inRange(), integerBetween(), jsonStrings() (+28 more)

### Community 12 - "foreignmodel.go"
Cohesion: 0.10
Nodes (28): foreignBlob, foreignBlobUse, foreignEvent, foreignRoute, foreignSchedule, foreignSecretStore, foreignSecretUse, foreignSetup (+20 more)

### Community 13 - "apigateway_test.go"
Cohesion: 0.16
Nodes (32): fakeGoogle, gatewayRoute, gatewaySpec, gatewayWorld, gatewayNamesFor(), openAPIDocument(), pathParameter(), asPartial() (+24 more)

### Community 14 - "pyfront/node.go"
Cohesion: 0.15
Nodes (9): shorten(), TestStringAnnotationParsingStopsAtTheDeadline(), convert(), firstSyntaxError(), newSpend(), parseSource(), budget, syntaxError (+1 more)

### Community 17 - ".converge"
Cohesion: 0.12
Nodes (12): clients, cloudFrontDriver, contains(), load(), TestClientOfCachesPerRegion(), clientOf(), cdnServedFunctions(), distributionTag() (+4 more)

### Community 18 - "s3_test.go"
Cohesion: 0.18
Nodes (31): awsString(), newHarness(), obj(), bucketEntry(), bucketState(), rulesOf(), siteOptions(), TestDeleteKeysBatchesAndReportsFailures() (+23 more)

### Community 19 - "decl_test.go"
Cohesion: 0.24
Nodes (17): awsCert(), bucketStore(), newEdgeValidator(), TestCacheAndInstanceDuplicatesAgainstModel(), TestCDNDeclValidate(), TestCertDeclDuplicateAndSuccess(), TestDeclValidationWithoutSyntaxTree(), TestDNSDeclSuccess() (+9 more)

### Community 20 - "Binding"
Cohesion: 0.17
Nodes (8): firstIdentifier(), isLiteral(), isScopeNode(), Binding, bindKind, Ref, refKind, Scope

### Community 21 - ".foldNode"
Cohesion: 0.43
Nodes (4): errNotConstOr(), stringValue(), unescape(), value

### Community 24 - "secrets_test.go"
Cohesion: 0.10
Nodes (42): CheckEnvFileIgnored(), CheckEnvironment(), Groups(), open(), Region(), Set(), Status(), basic() (+34 more)

### Community 25 - "edgeHarness"
Cohesion: 0.13
Nodes (24): TestLambdaAdoptIsNilWhenTheFunctionIsMissing(), TestLambdaAdoptRefusesAContainerImage(), TestLambdaAdoptRefusesAnARNOfAnotherFunction(), TestS3AdoptIsNilWhenTheBucketIsMissing(), TestS3AdoptSaysWhenTheBucketIsNotReadable(), TestScheduleAdoptIsNilWhenMissingAndRefusesAForeignARN(), edgeHarness(), streamEntry() (+16 more)

### Community 26 - "sitesync_test.go"
Cohesion: 0.12
Nodes (22): gcsTarget, DiffSite(), Discard(), Fingerprint(), InBatches(), ReadFiles(), Remove(), Rules() (+14 more)

### Community 27 - ".Update"
Cohesion: 0.24
Nodes (9): differences(), optionString(), outputsOf(), outputString(), wantedOf(), client, database, project (+1 more)

### Community 28 - "golang_test.go"
Cohesion: 0.13
Nodes (43): TestGoLoopDetection(), TestGoRuntimeAndEntryPointNeedProviderGCP(), NewGo(), analyzeGo(), analyzeGoWith(), balanced(), goProject(), replaceProject() (+35 more)

### Community 29 - "Graph"
Cohesion: 0.18
Nodes (13): Graph, pair, siteRecord, cyclic(), nodes(), sortPositions(), splitPosition(), summarize() (+5 more)

### Community 30 - "index_test.go"
Cohesion: 0.12
Nodes (30): stubDriver, credentials, lazyTransport, getenv(), APIKey(), init(), NewDrivers(), desired() (+22 more)

### Community 31 - "RecordType"
Cohesion: 0.06
Nodes (26): fakeDNS, Driver, fakeRoute53, gandiDriver, Record, RecordType, route53API, route53Driver (+18 more)

### Community 32 - "github.com/aws/aws-sdk-go-v2/service/s3.Options"
Cohesion: 0.06
Nodes (3): BucketPolicyAPI, S3API, checkBucketAbsent()

### Community 33 - "edge_test.go"
Cohesion: 0.06
Nodes (22): Factory, Options, vercelCase, TestAllowedMethodsMapsToTheThreeSets(), TestAttachedOriginsKeepTheirShapeAndGetDefaults(), TestOpenFunctionOriginsSkipTheAccessControl(), TestParseJSONMapRejectsNull(), Create() (+14 more)

### Community 35 - "Project"
Cohesion: 0.17
Nodes (13): Artifact, Blob, Event, File, newCall, Project, Route, Router (+5 more)

### Community 36 - "NewProject"
Cohesion: 0.08
Nodes (32): TestAmbientMergesAreNotRead(), TestAugmentedGenericInterfacesAreNotRead(), TestGenericsInNamespacesAreNotRead(), TestLibraryGenericTypesStayUnread(), TestMergedGenericBasesAreNotRead(), namespaceBinding(), TestNamespaceTargetRefusesUntraceableExports(), NewProject() (+24 more)

### Community 37 - ".pos"
Cohesion: 0.16
Nodes (12): newBudget(), unsupported(), isNone(), args, Artifact, Blob, Event, newCall (+4 more)

### Community 38 - ".readRoutes"
Cohesion: 0.10
Nodes (15): CronDecl, Policy, Schedule, ScheduleDecl, scheduledMethod, compiledExtension(), literalScript(), outsideRoot() (+7 more)

### Community 39 - "webhook_test.go"
Cohesion: 0.19
Nodes (14): generateFixture(), TestOpenRouteMarksOnlyItsFunction(), TestOpenRouteNeedsAWS(), TestOpenRouteRules(), TestOpenRouteSkipsTokenVerification(), TestOpenRouteWarnsAndNamesItsFunction(), TestConfigTextRoundTripsEveryRunOfDollars(), TestEncodeEscapesLiteralDollarBracesAndKeepsReferences() (+6 more)

### Community 40 - "Project"
Cohesion: 0.21
Nodes (12): checkForbiddenImport(), dottedText(), forbiddenDotted(), Load(), parentName(), recoverTo(), refFor(), position() (+4 more)

### Community 42 - "Model"
Cohesion: 0.08
Nodes (14): Bus, eventMethod, EventTrigger, Function, IncludeFile, Instance, JwtSettings, Model (+6 more)

### Community 43 - "gofront/load.go"
Cohesion: 0.09
Nodes (13): Decl, declKind, limited, method, span, Unsupported, defaultName(), Load() (+5 more)

### Community 44 - "testing.T"
Cohesion: 0.05
Nodes (62): TestUsageListsEveryParsedOption(), TestBlobOperationsMatchThePackage(), gcpGoProject(), gcpGoSource(), TestCheckGCPSourceZipMarker(), TestGoOnGCPDefaultsTheRuntimeAndEntryPoint(), TestGoOnGCPIsAForeignSourceFunction(), TestGoOnGCPRefusals() (+54 more)

### Community 45 - "github.com/elaous/cloudgear/cli/internal/jsonx.Value"
Cohesion: 0.11
Nodes (22): assertPolicyDocument(), filled(), finiteJSON(), jsTruthy(), jsUnits(), stringsValue(), exportTargets(), resolveExports() (+14 more)

### Community 46 - "cloudfront.go"
Cohesion: 0.19
Nodes (20): attachedBehavior, attachedOrigin, cdnBehavior, cdnSpec, distributionInputs, functionOrigin, jsonMap, allowedMethods() (+12 more)

### Community 47 - "frontend.go"
Cohesion: 0.07
Nodes (17): EnvUse, EnvVar, Frontend, Go, Input, Python, TypeScript, TestFrontendForPicksTheLanguageByExtension() (+9 more)

### Community 48 - "analyze.go"
Cohesion: 0.31
Nodes (9): mailAddressDomain(), onDomain(), broadStatements(), bucketWildcard(), readJSONC(), stripComments(), GraphPath(), TestGraphPathSitsBesideTheConfig() (+1 more)

### Community 49 - "Node"
Cohesion: 0.10
Nodes (12): resolved, undecodable(), inLoop(), isBoundClosure(), isIterationCallback(), scopeOf(), envName(), envReferenceText() (+4 more)

### Community 50 - "outputsMap"
Cohesion: 0.17
Nodes (23): noWrites(), TestCertificateAdoptPicksTheIssuedOneThatExpiresLast(), TestLambdaAdoptExportsTheRolePolicies(), TestS3AdoptExportsThePolicyWithoutCDNStatements(), TestScheduleAdoptRecordsAnExistingRule(), cacheEntry(), ecrEntry(), networkHarness() (+15 more)

### Community 51 - "Analyzer"
Cohesion: 0.17
Nodes (9): Analyzer, Store, tallies, tally, Zone, addUnique(), isAliasInit(), storeCall() (+1 more)

### Community 52 - "Project"
Cohesion: 0.09
Nodes (14): traceableExport(), moduleSpecifiers(), collectAmbient(), findUp(), matchPattern(), packageName(), sortedPatterns(), closureEntry (+6 more)

### Community 54 - ".NamedChildren"
Cohesion: 0.14
Nodes (9): annotatedType(), assertedType(), isConstructorRead(), isConstructorSide(), pathSegments(), primitiveType(), samePath(), typeParameter() (+1 more)

### Community 55 - "config/load.go"
Cohesion: 0.09
Nodes (40): behavior, origin, Result, hostPair, providerRegion, block(), insert(), originsOf() (+32 more)

### Community 56 - "desired.go"
Cohesion: 0.06
Nodes (62): Config, DNSZone, Endpoints(), output(), site(), TestEndpointsListTheGCPGatewayAsTheAPI(), Decode(), TestMailerBlockDecodesWithTokenAndRegion() (+54 more)

### Community 57 - ".typeOf"
Cohesion: 0.15
Nodes (11): aliasLiteral(), destructuredKey(), mappedShape(), overloaded(), returnText(), sameShape(), sameType(), spreadAfter() (+3 more)

### Community 58 - "File"
Cohesion: 0.14
Nodes (7): wrappedDefaultExport(), bind(), insideNamespace(), newScope(), export, File, Scope

### Community 60 - ".ChildByField"
Cohesion: 0.14
Nodes (17): AllFunctionLikes(), declaresRouter(), FunctionLikes(), isDeclarationOnly(), isEnvAccess(), isGuardBranch(), isOptionalRead(), isWrite() (+9 more)

### Community 61 - "Node"
Cohesion: 0.12
Nodes (14): asserted(), keyName(), memberName(), staticMember(), holdsData(), ownerNames(), parameterProperties(), plainLiteral() (+6 more)

### Community 62 - "propName"
Cohesion: 0.10
Nodes (12): CertDecl, certResolver, Dns, DNSDecl, declaredNameOf(), functionNode(), propName(), argAt() (+4 more)

### Community 63 - "graph/graph.go"
Cohesion: 0.15
Nodes (28): Edge, Graph, Kind, Node, placed, Style, drawEdge(), drawLegend() (+20 more)

### Community 64 - "config.pb.go"
Cohesion: 0.09
Nodes (8): file_cloudgear_config_v1_config_proto_init(), init(), file_cloudgear_v1_dns_proto_init(), init(), Env, Env_Value, Env_ValueFrom, isEnv_Source

### Community 65 - "types.go"
Cohesion: 0.09
Nodes (39): fakeBundles, File, Reader, API, AttachedBehavior, AttachedOrigin, Bundle, CDN (+31 more)

### Community 67 - ".literalToJSON"
Cohesion: 0.16
Nodes (8): pathCall, SecretBinding, secretPath, secretStore, literalText(), secretString(), decodeUnits(), unescape()

### Community 68 - "generate.go"
Cohesion: 0.09
Nodes (36): carriedOrigins, Options, Result, shownError, TestFitName(), fitName(), serviceAccountIdFor(), TestLoopNoticesNameEachCallInALoop() (+28 more)

### Community 70 - "google.golang.org/protobuf/runtime/protoimpl.MessageState"
Cohesion: 0.09
Nodes (3): AttachedBehavior, EventTrigger, QuerySchedule

### Community 71 - ".where"
Cohesion: 0.09
Nodes (18): accessFound, Mailer, MailerDecl, storePolicy, arguments(), firstParameter(), firstUnits(), unsupported() (+10 more)

### Community 72 - "message"
Cohesion: 0.10
Nodes (16): decoder, message, jsonObject(), options(), truthy(), checkSecretPath(), allDots(), AssertS3BucketName() (+8 more)

### Community 73 - "Dns"
Cohesion: 0.10
Nodes (3): file_cloudgear_v1_dns_proto_rawDescGZIP(), Dns, DnsProvider

### Community 75 - "s3store.go"
Cohesion: 0.05
Nodes (50): options, ask(), assertNoUnsavedState(), driverEnv(), findUnsavedStates(), gitUserName(), parseExtraTags(), printDeployed() (+42 more)

### Community 76 - "capability.go"
Cohesion: 0.24
Nodes (12): BlobStoreOf(), Capability(), CheckProvider(), lookupOption(), ProviderOfType(), toKV(), validate(), ValidateConfig() (+4 more)

### Community 78 - "gcp/index.go"
Cohesion: 0.13
Nodes (18): Deps, Tag, TestBaseTagsOrderAndValues(), TestBaseTagsRejects(), TestTagValueSanitizes(), operationID(), allowedTagRune(), baseTags() (+10 more)

### Community 79 - "main_test.go"
Cohesion: 0.17
Nodes (23): golden, result, resolvedVersion(), build(), compare(), loadGoldens(), runCLI(), stateCaseName() (+15 more)

### Community 81 - "pyfront/scan.go"
Cohesion: 0.13
Nodes (10): addUnique(), enclosingClass(), firstParam(), localFunc(), sortedKeys(), BlobUse, EnvUse, EnvVar (+2 more)

### Community 82 - "analyzeFiles"
Cohesion: 0.29
Nodes (16): analyzeFiles(), TestResultsAndClassBasesAreNeverHalfRead(), usedResources(), TestCallsOnValuesOfAKnownClass(), TestCallsReachImplementationsAndOverrides(), TestCircularTypeofDoesNotCrash(), TestDataMembersAreNotExpanded(), TestErrorSubclassesAreNotSubclassesOfEverything() (+8 more)

### Community 83 - "tags.go"
Cohesion: 0.23
Nodes (9): Tag, Tagger, TagInput, Tags, TestTaggerAddsResource(), s3Tags(), baseTags(), taggerFor() (+1 more)

### Community 85 - "go/ast.Expr"
Cohesion: 0.21
Nodes (6): fieldDecl, Package, importOf(), libSel(), identsOf(), unparen()

### Community 87 - ".HasChildOfType"
Cohesion: 0.20
Nodes (12): buildKind, plainMethod(), accessorDecorated(), builds(), declFunction(), decorated(), extendsOf(), instanceofTarget() (+4 more)

### Community 88 - "cron.go"
Cohesion: 0.23
Nodes (14): cronField, Declined, checkEventBridgeCron(), mapCron(), normalizeCron(), cronFieldValue(), expandDaysOfWeek(), isASCII() (+6 more)

### Community 90 - "wantCalls"
Cohesion: 0.30
Nodes (14): harness, apiCDN(), cdnContext(), cdnHarness(), siteCDN(), TestCloudFrontCreatesAFunctionDistribution(), TestCloudFrontCreatesASiteDistribution(), TestCloudFrontDeleteDisablesWaitsAndCleansUp() (+6 more)

### Community 93 - ".Create"
Cohesion: 0.37
Nodes (6): s3Driver, createBucketError(), specOptions(), TestS3UpdateKeepsRemovedFilesWithoutPrune(), TestS3UpdateUploadsChangedFilesAndPrunes(), ReadManifest()

### Community 95 - "gofront/scan.go"
Cohesion: 0.21
Nodes (8): EnvUse, EnvVar, pathVar, SecretUse, addUnique(), isDeclaration(), isPureStd(), sortedKeys()

### Community 98 - "analyze/edge.go"
Cohesion: 0.35
Nodes (8): asciiOnly(), defaultZone(), isWithinZone(), newDNS(), normalizeCertDomain(), normalizeHostname(), trimASCII(), ShowEnvReferences()

### Community 99 - "debuglog.go"
Cohesion: 0.60
Nodes (3): Enabled(), Stderr(), Writer()

### Community 100 - "certHarness"
Cohesion: 0.27
Nodes (10): TestCertificateAdoptIsNilWithoutAMatchAndRecordsADifferentKey(), certEntry(), certHarness(), TestCertificateCreateKeepsTheARNWhenValidationFails(), TestCertificateCreateRefusesAForeignRecordOnTheDomain(), TestCertificateCreateValidatesThroughDNS(), TestCertificateDeleteWaitsWhileInUse(), TestCertificateUpdateOfAnIssuedCertificateDoesNothing() (+2 more)

### Community 101 - "instanceHarness"
Cohesion: 0.42
Nodes (8): instanceEntry(), instanceHarness(), runningInstance(), TestInstanceCreateTriesTheNextSubnetWhenATypeIsUnsupported(), TestInstanceDeleteTerminatesAndWaits(), TestInstanceLeavesAStoppedInstanceAlone(), TestInstanceRefusesForeignAndMismatchedInstances(), TestInstanceUpdateRefusesCreateOnlyOptions()

### Community 105 - "siteMetadata"
Cohesion: 0.60
Nodes (4): corsOf(), sameJSON(), siteMetadata(), websiteOf()

### Community 106 - "context.Context"
Cohesion: 0.12
Nodes (14): GatewayDeps, gatewayDriver, gatewayNames, gatewayOperation, gatewayResource, apiPath(), configSuffix(), gatewayPath() (+6 more)

### Community 109 - "usageEdges"
Cohesion: 0.67
Nodes (3): adder, BlobAccesses(), usageEdges()

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/cli`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 414 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **27 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Project` connect `Project` to `.Analyze`, `NewProject`, `frontend.go`, `analyze.go`, `Node`, `Analyzer`, `.NamedChildren`, `.typeOf`, `.ChildByField`, `Node`, `propName`, `generate.go`, `.accessIdentity`, `.merge`?**
  _High betweenness centrality (0.044) - this node is a cross-community bridge._
- **What connects `github.com/elaous/cloudgear/cli` to the rest of the system?**
  _1 weakly-connected nodes found - possible missing edges._
- **Should `Option` be split into smaller, more focused modules?**
  _Cohesion score 0.09080841638981174 - nodes in this community are weakly interconnected._
- **Why does `fakeCloud` connect `fakeCloud` to `github.com/aws/aws-sdk-go-v2/service/iam.Options`, `sitesync_test.go`, `github.com/aws/aws-sdk-go-v2/service/s3.Options`, `edge_test.go`, `github.com/aws/aws-sdk-go-v2/service/eventbridge.Options`, `github.com/aws/aws-sdk-go-v2/service/lambda.Options`, `wantCalls`?**
  _High betweenness centrality (0.041) - this node is a cross-community bridge._
- **Should `python_test.go` be split into smaller, more focused modules?**
  _Cohesion score 0.0819252432155658 - nodes in this community are weakly interconnected._
- **Why does `Model` connect `Model` to `Option`, `python_test.go`, `Open`, `.Analyze`, `foreignmodel.go`, `decl_test.go`, `golang_test.go`, `NewProject`, `.readRoutes`, `frontend.go`, `analyze.go`, `Node`, `Analyzer`, `propName`, `generate.go`, `.where`, `analyzeFiles`?**
  _High betweenness centrality (0.031) - this node is a cross-community bridge._
- **Should `github.com/elaous/cloudgear/cli/internal/jsonx.Object` be split into smaller, more focused modules?**
  _Cohesion score 0.08090957165520889 - nodes in this community are weakly interconnected._