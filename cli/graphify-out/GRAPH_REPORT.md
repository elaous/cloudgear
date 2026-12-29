# Graph Report - cli  (2026-12-29)

## Corpus Check
- 366 files · ~378,124 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 8 file(s) not represented in the graph (top: .cdn 2, .prototxt 2, .warnings 2)

## Summary
- 3676 nodes · 13918 edges · 130 communities (103 shown, 27 thin omitted)
- Extraction: 77% EXTRACTED · 23% INFERRED · 0% AMBIGUOUS · INFERRED: 3142 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `16272662`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Certificate
- walker
- python_test.go
- walker
- functionDriver
- fakeCloud
- gobuild_test.go
- confine.Root
- Open
- .readRoutes
- go_pkg_strings
- options.go
- .validate
- apigateway_test.go
- pyfront/node.go
- Unsupported
- .converge
- s3_test.go
- decl_test.go
- Binding
- runApply
- github.com/elaous/cloudgear/cli
- github.com/aws/aws-sdk-go-v2/service/iam.Options
- secrets_test.go
- edgeHarness
- sitesync.go
- DesiredEntry
- golang_test.go
- callgraph.go
- index_test.go
- RecordType
- github.com/aws/aws-sdk-go-v2/service/s3.Options
- cloudfront.go
- github.com/aws/aws-sdk-go-v2/service/eventbridge.Options
- Project
- NewProject
- pyfront/read.go
- Option
- Field
- Project
- github.com/aws/aws-sdk-go-v2/service/lambda.Options
- Model
- gofront/load.go
- testing.T
- github.com/elaous/cloudgear/cli/internal/jsonx.Value
- buildDistributionConfig
- Frontend
- main.go
- cloudfront_adopt.go
- edge_test.go
- Node
- Project
- CloudFrontAPI
- .ChildByField
- Expand
- desired.go
- Node
- File
- Function
- Node
- Node
- Analyzer
- graph/graph.go
- config.pb.go
- types.go
- Api
- .arrayItems
- generateWith
- Config
- google.golang.org/protobuf/runtime/protoimpl.MessageState
- .Analyze
- message
- Dns
- Dns
- S3Store
- capability.go
- google.golang.org/protobuf/runtime/protoimpl.UnknownFields
- factory
- main_test.go
- google.golang.org/protobuf/reflect/protoreflect.Message
- .Reference
- analyzeFiles
- tags.go
- file_cloudgear_config_v1_config_proto_rawDescGZIP
- s3store_test.go
- Mailer
- tsfront/lazy.go
- cron.go
- SecretBinding
- Node
- tomlReader
- Resource
- Config
- SecretRef
- gofront/scan.go
- Identity
- Source
- newDNS
- debuglog.go
- s3store.go
- State
- BusDecl
- OptionalString
- grantsFailed
- inHandler
- context.Context
- DesiredEntries
- site/validate.go
- File
- runGenerate
- Decl
- .ChangeResourceRecordSets
- estimate_test.go
- loadCorpus
- credentials
- route53Driver
- Record
- .call
- sitesync_test.go
- Value
- bundles_test.go
- .mirror
- book.go
- config/validate.go
- outputsMap
- Options
- .validate
- foreignRoute
- shownError

## God Nodes (most connected - your core abstractions)
1. `Node` - 228 edges
2. `Analyzer` - 171 edges
3. `Project` - 170 edges
4. `Node` - 108 edges
5. `Model` - 69 edges
6. `fakeCloud` - 61 edges
7. `walker` - 58 edges
8. `Project` - 58 edges
9. `walker` - 52 edges
10. `DesiredEntry` - 44 edges

## Surprising Connections (you probably didn't know these)
- `clientOf()` --calls--> `build()`  [INFERRED]
  internal/drivers/aws/clients.go → cmd/cloudgear/main_test.go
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

## Communities (130 total, 27 thin omitted)

### Community 0 - "Certificate"
Cohesion: 0.24
Nodes (12): API, CDNDecl, Certificate, edgeValidator, RouterCDNDecl, behaviorCount(), directCalls(), isWildcardDomain() (+4 more)

### Community 1 - "walker"
Cohesion: 0.11
Nodes (15): ownerOf(), addUnique(), enclosingClass(), envEscape(), firstParam(), implicitPrefix(), isPureStd(), localFunc() (+7 more)

### Community 2 - "python_test.go"
Cohesion: 0.08
Nodes (63): TestPythonLoopDetection(), gcpPyProject(), TestPythonOnGCPDefaultsAndWarnsWhenHandlerIsNotBound(), TestPythonOnGCPIsAForeignSourceFunction(), TestPythonOnGCPRefusals(), TestPythonOnGCPWarnsOnlyWhenTheSetupFileIsMainPy(), NewPython(), analyzePython() (+55 more)

### Community 3 - "walker"
Cohesion: 0.16
Nodes (4): bindKey, walker, isDeclaration(), isPureStd()

### Community 4 - "functionDriver"
Cohesion: 0.09
Nodes (20): Deps, FunctionDeps, functionDriver, inspected, operation, Tag, text(), buildSettings() (+12 more)

### Community 6 - "gobuild_test.go"
Cohesion: 0.25
Nodes (24): call, Runner, Spec, Build(), Exec(), physicalDirInside(), fake(), needGo() (+16 more)

### Community 7 - "confine.Root"
Cohesion: 0.14
Nodes (12): Module, checkGCPSourceZip(), checkMarkerEntry(), checkTree(), exists(), ReadModule(), readModuleAt(), checkGCPGoZip() (+4 more)

### Community 8 - "Open"
Cohesion: 0.13
Nodes (17): architectureIn(), DeclaredArchitecture(), ProjectName(), Open(), TestAnAbsoluteLinkInsideTheRootIsRefusedAndNamed(), TestASwapBetweenCheckAndReadIsRejected(), TestReadDirIsSortedByName(), TestReadsInsideAndRejectsLinksOutside() (+9 more)

### Community 9 - ".readRoutes"
Cohesion: 0.11
Nodes (18): IncludeFile, JwtSettings, Route, routeSettings, BundleSpec, compiledExtension(), literalScript(), moduleSpecifiers() (+10 more)

### Community 10 - "go_pkg_strings"
Cohesion: 0.16
Nodes (12): hostPair, providerRegion, operationFailed, checkHost(), checkPath(), checkRegion(), checkReplaced(), hostPairs() (+4 more)

### Community 11 - "options.go"
Cohesion: 0.16
Nodes (23): cacheControlRules(), corsRules(), gcsCorsRules(), idList(), inRange(), integerBetween(), jsonStrings(), matchesPattern() (+15 more)

### Community 12 - ".validate"
Cohesion: 0.50
Nodes (3): TriggerDecl, assertEventSource(), assertEventType()

### Community 13 - "apigateway_test.go"
Cohesion: 0.18
Nodes (34): fakeGoogle, gatewayWorld, gatewayNamesFor(), adopt(), adoptWorld(), asPartial(), gatewayContext(), gatewayEntry() (+26 more)

### Community 14 - "pyfront/node.go"
Cohesion: 0.22
Nodes (6): convert(), firstSyntaxError(), parseSource(), budget, syntaxError, Unsupported

### Community 17 - ".converge"
Cohesion: 0.12
Nodes (10): clients, cloudFrontDriver, contains(), load(), TestClientOfCachesPerRegion(), clientOf(), cdnServedFunctions(), distributionTag() (+2 more)

### Community 18 - "s3_test.go"
Cohesion: 0.13
Nodes (39): s3Driver, awsString(), newHarness(), obj(), createBucketError(), specOptions(), bucketEntry(), bucketState() (+31 more)

### Community 19 - "decl_test.go"
Cohesion: 0.29
Nodes (15): awsCert(), bucketStore(), newEdgeValidator(), TestCacheAndInstanceDuplicatesAgainstModel(), TestCDNDeclValidate(), TestCertDeclDuplicateAndSuccess(), TestDNSDeclSuccess(), TestEdgeClaims() (+7 more)

### Community 20 - "Binding"
Cohesion: 0.19
Nodes (8): firstIdentifier(), isLiteral(), isScopeNode(), Binding, bindKind, Ref, refKind, Scope

### Community 21 - "runApply"
Cohesion: 0.14
Nodes (23): options, ask(), assertNoUnsavedState(), driverEnv(), findUnsavedStates(), gitUserName(), parseExtraTags(), printDeployed() (+15 more)

### Community 24 - "secrets_test.go"
Cohesion: 0.09
Nodes (43): CheckEnvFileIgnored(), CheckEnvironment(), Groups(), open(), Region(), Set(), Status(), basic() (+35 more)

### Community 25 - "edgeHarness"
Cohesion: 0.10
Nodes (32): TestCertificateAdoptIsNilWithoutAMatchAndRecordsADifferentKey(), TestLambdaAdoptIsNilWhenTheFunctionIsMissing(), TestLambdaAdoptRefusesAContainerImage(), TestLambdaAdoptRefusesAnARNOfAnotherFunction(), TestS3AdoptIsNilWhenTheBucketIsMissing(), TestS3AdoptSaysWhenTheBucketIsNotReadable(), TestScheduleAdoptIsNilWhenMissingAndRefusesAForeignARN(), certEntry() (+24 more)

### Community 26 - "sitesync.go"
Cohesion: 0.20
Nodes (12): gcsTarget, DiffSite(), Discard(), Fingerprint(), InBatches(), Remove(), SyncFiles(), upload() (+4 more)

### Community 27 - "DesiredEntry"
Cohesion: 0.09
Nodes (24): fakeContext, gcsDriver, accessPrevention(), corsOf(), locationOf(), manifestOutputs(), sameJSON(), siteMetadata() (+16 more)

### Community 28 - "golang_test.go"
Cohesion: 0.12
Nodes (47): TestGoLoopDetection(), gcpGoProject(), gcpGoSource(), TestGoOnGCPDefaultsTheRuntimeAndEntryPoint(), TestGoOnGCPIsAForeignSourceFunction(), TestGoOnGCPRefusals(), TestGoRuntimeAndEntryPointNeedProviderGCP(), NewGo() (+39 more)

### Community 29 - "callgraph.go"
Cohesion: 0.17
Nodes (16): StoreCall, Call, Graph, pair, siteRecord, cyclic(), nodes(), sortPositions() (+8 more)

### Community 30 - "index_test.go"
Cohesion: 0.20
Nodes (24): stubDriver, NewDrivers(), desired(), newFake(), outputsMap(), serveNeon(), stored(), TestAdoptKeepsExistingProjectAndReportsDifferences() (+16 more)

### Community 31 - "RecordType"
Cohesion: 0.19
Nodes (11): RecordType, vercelDriver, vercelRecord, RelativeName(), TestConformanceVercel(), vercelDistinct(), vercelFormat(), vercelKey() (+3 more)

### Community 32 - "github.com/aws/aws-sdk-go-v2/service/s3.Options"
Cohesion: 0.05
Nodes (3): BucketPolicyAPI, S3API, checkBucketAbsent()

### Community 33 - "cloudfront.go"
Cohesion: 0.10
Nodes (10): Factory, vercelCase, TestSafeNameReplacesEachUTF16Unit(), TestDNSForRequiresFactory(), TestExtraDriversAreRegistered(), TestParseArn(), TestResolveRegionPrecedence(), Register() (+2 more)

### Community 35 - "Project"
Cohesion: 0.23
Nodes (10): Artifact, Event, File, newCall, Project, Route, Router, Schedule (+2 more)

### Community 36 - "NewProject"
Cohesion: 0.09
Nodes (31): TestFrontendForPicksTheLanguageByExtension(), frontendFor(), TestAmbientMergesAreNotRead(), TestAugmentedGenericInterfacesAreNotRead(), TestGenericsInNamespacesAreNotRead(), TestLibraryGenericTypesStayUnread(), TestMergedGenericBasesAreNotRead(), namespaceBinding() (+23 more)

### Community 37 - "pyfront/read.go"
Cohesion: 0.12
Nodes (14): errNotConstOr(), newBudget(), stringValue(), unescape(), isNone(), Artifact, Blob, Event (+6 more)

### Community 38 - "Option"
Cohesion: 0.08
Nodes (19): BlobDecl, CDN, CronDecl, Option, Policy, Resource, Schedule, ScheduleDecl (+11 more)

### Community 39 - "Field"
Cohesion: 0.18
Nodes (18): carriedOrigins, dnsFields(), edgeFields(), msg(), num(), previousAttached(), rawToAnalyzerText(), resourceMsg() (+10 more)

### Community 40 - "Project"
Cohesion: 0.16
Nodes (14): checkForbiddenImport(), dottedText(), forbiddenDotted(), Load(), parentName(), recoverTo(), refFor(), newSpend() (+6 more)

### Community 42 - "Model"
Cohesion: 0.06
Nodes (32): Bus, Cache, Foreign, foreignBlob, foreignBlobUse, foreignSecretStore, foreignSecretUse, foreignSetup (+24 more)

### Community 43 - "gofront/load.go"
Cohesion: 0.12
Nodes (13): fieldDecl, limited, Package, Unsupported, defaultName(), importOf(), libSel(), Load() (+5 more)

### Community 44 - "testing.T"
Cohesion: 0.05
Nodes (72): TestUsageListsEveryParsedOption(), TestBlobOperationsMatchThePackage(), TestCheckGCPSourceZipMarker(), writeEntriesZip(), TestLoadStopsAtTheDeadline(), TestStringAnnotationParsingStopsAtTheDeadline(), TestAliasesOfLibraryTypesStayQuiet(), TestAssertedPartialObjectsCanStandForLibraryInterfaces() (+64 more)

### Community 45 - "github.com/elaous/cloudgear/cli/internal/jsonx.Value"
Cohesion: 0.12
Nodes (17): PolicyDecl, assertPolicyDocument(), assertPolicyName(), broadStatements(), bucketWildcard(), filled(), finiteJSON(), jsTruthy() (+9 more)

### Community 46 - "buildDistributionConfig"
Cohesion: 0.12
Nodes (19): distributionInputs, functionOrigin, allowedMethods(), buildDistributionConfig(), lambdaOAC(), mergeConfig(), methodList(), notEmpty() (+11 more)

### Community 47 - "Frontend"
Cohesion: 0.11
Nodes (5): Frontend, Go, TypeScript, ProjectName(), projectName()

### Community 48 - "main.go"
Cohesion: 0.25
Nodes (5): EnvUse, EnvVar, mailAddressDomain(), onDomain(), ImportRef

### Community 49 - "cloudfront_adopt.go"
Cohesion: 0.12
Nodes (34): behavior, attachedBehavior, attachedOrigin, cdnBehavior, cdnSpec, foundDistribution, jsonMap, overwrite (+26 more)

### Community 50 - "edge_test.go"
Cohesion: 0.10
Nodes (44): harness, TestCloudFrontAdoptByARNChecksTheAliases(), TestCloudFrontAdoptIsNilWhenNoDistributionAnswersToTheDomain(), apiCDN(), cacheEntry(), cdnContext(), cdnHarness(), ecrEntry() (+36 more)

### Community 51 - "Node"
Cohesion: 0.05
Nodes (47): buildKind, loaded, reached, resolved, Store, storePolicy, tallies, tally (+39 more)

### Community 52 - "Project"
Cohesion: 0.08
Nodes (19): declarationFor(), dependsOn(), hasScript(), moduleSpecifiers(), findUp(), matchPattern(), packageName(), readJSONC() (+11 more)

### Community 54 - ".ChildByField"
Cohesion: 0.13
Nodes (11): indirectRequire(), annotatedType(), assertedType(), isConstructorRead(), isConstructorSide(), onlyProcessEnv(), pathSegments(), primitiveType() (+3 more)

### Community 55 - "Expand"
Cohesion: 0.09
Nodes (31): origin, Result, block(), insert(), originsOf(), Sync(), cdnState(), TestInsertAddsBlocksToTheMatchingBlock() (+23 more)

### Community 56 - "desired.go"
Cohesion: 0.11
Nodes (34): attachedSpec(), capability(), checkCloudFunctionSource(), databaseEnv(), gcpSourceRuntimeList(), globMatches(), idOf(), localeCompare() (+26 more)

### Community 57 - "Node"
Cohesion: 0.11
Nodes (15): accepts(), aliasLiteral(), argumentCount(), destructuredKey(), keyName(), mappedShape(), memberKey(), returnText() (+7 more)

### Community 58 - "File"
Cohesion: 0.11
Nodes (8): wrappedDefaultExport(), runsOnLoad(), bind(), insideNamespace(), newScope(), export, File, Scope

### Community 60 - "Node"
Cohesion: 0.12
Nodes (18): AllFunctionLikes(), declaresRouter(), FunctionLikes(), isDeclarationOnly(), isEnvAccess(), isGuardBranch(), isOptionalRead(), isWrite() (+10 more)

### Community 61 - "Node"
Cohesion: 0.16
Nodes (12): asserted(), memberName(), staticMember(), holdsData(), ownerNames(), parameterProperties(), plainLiteral(), privateMember() (+4 more)

### Community 62 - "Analyzer"
Cohesion: 0.11
Nodes (8): accessFound, Analyzer, certResolver, arguments(), argAt(), chainRoot(), hasProperty(), isClassNew()

### Community 63 - "graph/graph.go"
Cohesion: 0.14
Nodes (28): Edge, Graph, Kind, Node, placed, Style, drawEdge(), drawLegend() (+20 more)

### Community 64 - "config.pb.go"
Cohesion: 0.09
Nodes (8): file_cloudgear_config_v1_config_proto_init(), init(), file_cloudgear_v1_dns_proto_init(), init(), Env, Env_Value, Env_ValueFrom, isEnv_Source

### Community 65 - "types.go"
Cohesion: 0.14
Nodes (26): API, AttachedBehavior, AttachedOrigin, Bundle, CDN, Certificate, DNS, Env (+18 more)

### Community 67 - ".arrayItems"
Cohesion: 0.14
Nodes (9): eventMethod, EventTrigger, pathCall, SecretBinding, secretPath, secretStore, addEvents(), parseSecretPath() (+1 more)

### Community 68 - "generateWith"
Cohesion: 0.10
Nodes (19): Result, TestFitName(), fitName(), serviceAccountIdFor(), TestLoopNoticesNameEachCallInALoop(), runtimeOf(), blobEnvVar(), cacheEnvVar() (+11 more)

### Community 70 - "google.golang.org/protobuf/runtime/protoimpl.MessageState"
Cohesion: 0.09
Nodes (3): AttachedBehavior, EventTrigger, QuerySchedule

### Community 71 - ".Analyze"
Cohesion: 0.13
Nodes (13): scheduledMethod, Zone, decoratesSignature(), localeLess(), plainMethod(), projectBefore(), memberNameOf(), sortUTF16() (+5 more)

### Community 72 - "message"
Cohesion: 0.24
Nodes (5): decoder, message, jsonObject(), options(), truthy()

### Community 73 - "Dns"
Cohesion: 0.10
Nodes (3): file_cloudgear_v1_dns_proto_rawDescGZIP(), Dns, DnsProvider

### Community 75 - "S3Store"
Cohesion: 0.16
Nodes (7): openS3Store(), NewS3Store(), TestEndpoints(), TestForceUnlock(), heldLock, S3Options, S3Store

### Community 76 - "capability.go"
Cohesion: 0.22
Nodes (13): validateOptions(), BlobStoreOf(), Capability(), CheckProvider(), lookupOption(), ProviderOfType(), toKV(), validate() (+5 more)

### Community 78 - "factory"
Cohesion: 0.29
Nodes (7): Options, Create(), TestCreateBuildsTheVercelDriver(), factory(), regionFor(), TestFactoryBuildsEveryGCPDriverWithoutCredentials(), TestRegionPrecedence()

### Community 79 - "main_test.go"
Cohesion: 0.18
Nodes (24): golden, result, resolvedVersion(), build(), compare(), loadGoldens(), runCLI(), stateCaseName() (+16 more)

### Community 81 - ".Reference"
Cohesion: 0.15
Nodes (4): traceableExport(), ReadOnlyAccess(), collectAmbient(), sortedPatterns()

### Community 82 - "analyzeFiles"
Cohesion: 0.19
Nodes (20): analyzeFiles(), TestResultsAndClassBasesAreNeverHalfRead(), usedResources(), TestCallsOnValuesOfAKnownClass(), TestCallsReachImplementationsAndOverrides(), TestCircularTypeofDoesNotCrash(), TestDataMembersAreNotExpanded(), TestErrorSubclassesAreNotSubclassesOfEverything() (+12 more)

### Community 83 - "tags.go"
Cohesion: 0.17
Nodes (12): Tag, Tagger, TagInput, Tags, TestBaseTagsOrderAndValues(), TestBaseTagsRejects(), TestTaggerAddsResource(), TestTagValueSanitizes() (+4 more)

### Community 85 - "s3store_test.go"
Cohesion: 0.17
Nodes (21): backups(), classifiedFor(), newStore(), stateWith(), TestConcurrentReleaseRunsOnce(), TestDifferingLocalCopyIsBackedUp(), TestErrorHints(), TestFailedBackupKeepsTheLocalState() (+13 more)

### Community 87 - "tsfront/lazy.go"
Cohesion: 0.10
Nodes (26): loaderCall, loaderRead, loaderReading, loaderReads, plainLiteral(), requiredSpecifiers(), exportedDeclaration(), loaderArrow() (+18 more)

### Community 88 - "cron.go"
Cohesion: 0.23
Nodes (14): cronField, Declined, checkEventBridgeCron(), mapCron(), normalizeCron(), cronFieldValue(), expandDaysOfWeek(), isASCII() (+6 more)

### Community 90 - "Node"
Cohesion: 0.18
Nodes (9): shorten(), calleeName(), firstOfType(), inLoop(), isIterationCallback(), inStore(), isLoad(), args (+1 more)

### Community 93 - "Config"
Cohesion: 0.15
Nodes (13): Config, DNSZone, Assumptions, estimator, FunctionCost, Line, Part, PriceBook (+5 more)

### Community 95 - "gofront/scan.go"
Cohesion: 0.16
Nodes (9): BlobUse, EnvUse, EnvVar, pathVar, SecretUse, addUnique(), identsOf(), sortedKeys() (+1 more)

### Community 98 - "newDNS"
Cohesion: 0.19
Nodes (14): adder, BlobAccesses(), asciiOnly(), defaultZone(), isWithinZone(), newDNS(), normalizeCertDomain(), normalizeHostname() (+6 more)

### Community 99 - "debuglog.go"
Cohesion: 0.60
Nodes (3): Enabled(), Stderr(), Writer()

### Community 100 - "s3store.go"
Cohesion: 0.11
Nodes (20): compact(), defaultHolder(), DescribeLock(), exists(), newID(), parseLockInfo(), sameState(), TestLock() (+12 more)

### Community 101 - "State"
Cohesion: 0.13
Nodes (20): saver(), uniqueUnsavedFile(), output(), isOne(), jsDisplay(), Load(), Parse(), Save() (+12 more)

### Community 103 - "OptionalString"
Cohesion: 0.13
Nodes (17): CacheDecl, CacheRuleDecl, CertDecl, CorsRuleDecl, Dns, DNSDecl, Instance, InstanceDecl (+9 more)

### Community 105 - "inHandler"
Cohesion: 0.20
Nodes (21): reviewCase, analyzeHandler(), grants(), inHandler(), TestDefaultFunctionsQuotedExportsAndNamespacedBuses(), TestLazyLoadsGrantWhatStaticImportsDo(), TestLazyLoadsThatEscape(), TestLazyLoadTimeCode() (+13 more)

### Community 106 - "context.Context"
Cohesion: 0.11
Nodes (23): configList, GatewayDeps, gatewayDriver, gatewayNames, gatewayOperation, gatewayResource, gatewayRoute, gatewaySpec (+15 more)

### Community 107 - "DesiredEntries"
Cohesion: 0.18
Nodes (21): Endpoints(), site(), TestEndpointsListTheGCPGatewayAsTheAPI(), Decode(), TestMailerBlockDecodesWithTokenAndRegion(), TestManagedZoneIsPlannedBeforeItsIdentity(), TestZoneDeclaredTwiceIsOneBlockAndUnflaggedDeclarationsJoinIt(), DesiredEntries() (+13 more)

### Community 108 - "site/validate.go"
Cohesion: 0.19
Nodes (15): cacheMatches(), stringsValue(), AssertCorsRules(), assertGlobs(), AssertSiteFiles(), assertStrings(), AssertWebSiteDocuments(), hasWhitespace() (+7 more)

### Community 109 - "File"
Cohesion: 0.17
Nodes (10): fakeBundles, File, Reader, BundleReader, zipBundles, hashContents(), includedPath(), readRegular() (+2 more)

### Community 110 - "runGenerate"
Cohesion: 0.18
Nodes (16): runGenerate(), generatePython(), normalizeParity(), TestPythonAndGoVariantsGenerateTheSameModel(), TestPythonCrossLanguageFixtures(), compareGolden(), copyTree(), crosslangReport() (+8 more)

### Community 111 - "Decl"
Cohesion: 0.13
Nodes (8): Blob, Decl, declKind, method, SecretStore, Setup, span, readGo()

### Community 113 - "estimate_test.go"
Cohesion: 0.34
Nodes (13): Data, FunctionData, counts(), defaults(), estimate(), lambda(), TestAlwaysOnResourcesCostAMonth(), TestAStaleGraphIsRefused() (+5 more)

### Community 114 - "loadCorpus"
Cohesion: 0.22
Nodes (10): compareEnv(), loadCorpus(), TestAccessIdentitiesMatchTheTypeChecker(), TestCallIdentitiesMatchTheTypeChecker(), TestEnvUseMatchesTheTypeChecker(), TestEnvUseOfEveryFunctionMatchesTheTypeChecker(), TestReferencesMatchTheTypeChecker(), corpus (+2 more)

### Community 115 - "credentials"
Cohesion: 0.18
Nodes (6): credentials, lazyTransport, getenv(), APIKey(), init(), TestAPIKey()

### Community 116 - "route53Driver"
Cohesion: 0.31
Nodes (5): route53Driver, quoteTXT(), withTrailingDot(), TestRoute53FindsWildcardStoredAsOctalEscape(), TestRoute53UpsertGetAndRemove()

### Community 117 - "Record"
Cohesion: 0.24
Nodes (5): fakeDNS, Driver, Record, newRoute53Driver(), memoryTarget

### Community 118 - ".call"
Cohesion: 0.30
Nodes (4): gandiDriver, TestGandiDriverUsesRelativePathsAndTreatsMissingAsAbsent(), gandiFormat(), Deps

### Community 119 - "sitesync_test.go"
Cohesion: 0.27
Nodes (10): ReadFiles(), Rules(), Sync(), TestDiscardDeletesManifestAndWantedKeys(), TestInBatchesStopsAfterAFailure(), TestManifestRoundTripAndOutput(), TestSyncFilesKeepsRemovedKeysUnlessPruning(), TestSyncRefusesAChangedSite() (+2 more)

### Community 120 - "Value"
Cohesion: 0.18
Nodes (4): Bool, Number, String, Value

### Community 121 - "bundles_test.go"
Cohesion: 0.38
Nodes (9): NewReader(), setup(), TestReadBundleRefusesAbsoluteBundlePath(), TestReadBundleRefusesBundleOutsideConfigDir(), TestReadBundleRefusesLinkedFiles(), TestReadBundleRejectsChangedContent(), TestReadBundleRejectsEscapingInclude(), TestReadBundleVerifiesHashAndKeepsIncludedFiles() (+1 more)

### Community 122 - ".mirror"
Cohesion: 0.36
Nodes (4): entryCount(), readLocal(), sha256Hex(), TestLocalEntriesWithAnEmptyRemote()

### Community 123 - "book.go"
Cohesion: 0.46
Nodes (6): priceBook(), Book, Default(), keys(), Parse(), TestABookMustPriceEverything()

### Community 124 - "config/validate.go"
Cohesion: 0.39
Nodes (7): checkSecretPath(), allDots(), AssertS3BucketName(), assertS3BucketName(), assertSecretName(), parseSecretPath(), validName()

### Community 125 - "outputsMap"
Cohesion: 0.43
Nodes (7): noWrites(), TestCertificateAdoptPicksTheIssuedOneThatExpiresLast(), TestLambdaAdoptExportsTheRolePolicies(), TestS3AdoptExportsThePolicyWithoutCDNStatements(), TestScheduleAdoptRecordsAnExistingRule(), outputsMap(), TestReadSiteManifestRejectsDamagedOutput()

### Community 126 - "Options"
Cohesion: 0.40
Nodes (3): Options, TestGandiBoundsResponseAndHasTimeout(), newGandiDriver()

### Community 128 - "foreignRoute"
Cohesion: 0.67
Nodes (3): foreignEvent, foreignRoute, foreignSchedule

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/cli`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 423 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **27 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Project` connect `Project` to `NewProject`, `Frontend`, `main.go`, `Node`, `.ChildByField`, `Node`, `Node`, `Node`, `Analyzer`, `.Analyze`, `.Reference`, `Identity`?**
  _High betweenness centrality (0.054) - this node is a cross-community bridge._
- **What connects `github.com/elaous/cloudgear/cli` to the rest of the system?**
  _1 weakly-connected nodes found - possible missing edges._
- **Should `walker` be split into smaller, more focused modules?**
  _Cohesion score 0.10649350649350649 - nodes in this community are weakly interconnected._
- **Why does `Analyzer` connect `Analyzer` to `.readRoutes`, `Option`, `Model`, `main.go`, `Node`, `Project`, `File`, `.arrayItems`, `.Analyze`, `.Reference`, `tsfront/lazy.go`?**
  _High betweenness centrality (0.032) - this node is a cross-community bridge._
- **Should `python_test.go` be split into smaller, more focused modules?**
  _Cohesion score 0.0773892773892774 - nodes in this community are weakly interconnected._
- **Why does `fakeCloud` connect `fakeCloud` to `github.com/aws/aws-sdk-go-v2/service/iam.Options`, `github.com/aws/aws-sdk-go-v2/service/s3.Options`, `cloudfront.go`, `github.com/aws/aws-sdk-go-v2/service/eventbridge.Options`, `github.com/aws/aws-sdk-go-v2/service/lambda.Options`, `edge_test.go`, `Record`?**
  _High betweenness centrality (0.030) - this node is a cross-community bridge._
- **Should `functionDriver` be split into smaller, more focused modules?**
  _Cohesion score 0.09125188536953242 - nodes in this community are weakly interconnected._