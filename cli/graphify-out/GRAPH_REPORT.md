# Graph Report - cli  (2026-12-29)

## Corpus Check
- 366 files · ~378,053 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 8 file(s) not represented in the graph (top: .cdn 2, .prototxt 2, .warnings 2)

## Summary
- 3676 nodes · 13919 edges · 114 communities (88 shown, 26 thin omitted)
- Extraction: 77% EXTRACTED · 23% INFERRED · 0% AMBIGUOUS · INFERRED: 3143 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `1282ec22`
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
- pyfront/scan.go
- vercel_test.go
- options.go
- gofront/scan.go
- apigateway_test.go
- pyfront/node.go
- .foldNode
- Config
- .converge
- s3_test.go
- decl_test.go
- Binding
- .classesOf
- github.com/elaous/cloudgear/cli
- github.com/aws/aws-sdk-go-v2/service/iam.Options
- secrets_test.go
- sitesync.go
- .Update
- golang_test.go
- callgraph.go
- index_test.go
- RecordType
- github.com/aws/aws-sdk-go-v2/service/s3.Options
- adopt_core_test.go
- github.com/aws/aws-sdk-go-v2/service/eventbridge.Options
- Project
- NewProject
- pyfront/read.go
- Model
- Group
- Project
- github.com/aws/aws-sdk-go-v2/service/lambda.Options
- .analyze
- gofront/load.go
- testing.T
- github.com/elaous/cloudgear/cli/internal/jsonx.Value
- convert
- Frontend
- go_pkg_strings
- cloudfront_adopt.go
- edge_test.go
- .resolve
- CloudFrontAPI
- Expand
- desired.go
- Project
- Function
- Node
- Node
- Node
- graph/graph.go
- config.pb.go
- types.go
- Api
- generateWith
- Config
- google.golang.org/protobuf/runtime/protoimpl.MessageState
- message
- Dns
- Dns
- S3Store
- capability.go
- google.golang.org/protobuf/runtime/protoimpl.UnknownFields
- main_test.go
- google.golang.org/protobuf/reflect/protoreflect.Message
- .Reference
- analyzeFiles
- file_cloudgear_config_v1_config_proto_rawDescGZIP
- s3store_test.go
- Mailer
- tsfront/lazy.go
- cron.go
- SecretBinding
- tomlReader
- Resource
- Config
- SecretRef
- .resolveIdent
- Identity
- Source
- newDNS
- s3store.go
- State
- OptionalString
- inHandler
- context.Context
- DesiredEntries
- site/validate.go
- File
- Decl
- .ChangeResourceRecordSets
- estimate_test.go
- loadCorpus
- credentials
- route53Driver
- RecordType
- .call
- Value
- bundles_test.go
- .mirror
- book.go
- config/validate.go
- .validate
- foreignRoute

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
- `parse()` --calls--> `value`  [INFERRED]
  cmd/cloudgear/main.go → internal/analyze/pyfront/fold.go
- `clientOf()` --calls--> `build()`  [INFERRED]
  internal/drivers/aws/clients.go → cmd/cloudgear/main_test.go
- `retried()` --calls--> `run()`  [INFERRED]
  internal/drivers/gcp/functions.go → cmd/cloudgear/main.go
- `InBatches()` --calls--> `run()`  [INFERRED]
  internal/drivers/sitesync/sitesync.go → cmd/cloudgear/main.go
- `TestEnvFileGuard()` --calls--> `run()`  [INFERRED]
  internal/secrets/secrets_test.go → cmd/cloudgear/main.go

## Import Cycles
- None detected.

## Communities (114 total, 26 thin omitted)

### Community 0 - "Certificate"
Cohesion: 0.22
Nodes (13): API, CDN, CDNDecl, Certificate, edgeValidator, RouterCDNDecl, behaviorCount(), directCalls() (+5 more)

### Community 1 - "walker"
Cohesion: 0.12
Nodes (15): shorten(), TestStringAnnotationParsingStopsAtTheDeadline(), calleeName(), firstOfType(), inLoop(), isIterationCallback(), ownerOf(), envEscape() (+7 more)

### Community 2 - "python_test.go"
Cohesion: 0.08
Nodes (62): TestPythonLoopDetection(), gcpPyProject(), TestPythonOnGCPDefaultsAndWarnsWhenHandlerIsNotBound(), TestPythonOnGCPIsAForeignSourceFunction(), TestPythonOnGCPRefusals(), TestPythonOnGCPWarnsOnlyWhenTheSetupFileIsMainPy(), NewPython(), analyzePython() (+54 more)

### Community 3 - "walker"
Cohesion: 0.16
Nodes (4): bindKey, BlobUse, pathVar, walker

### Community 4 - "functionDriver"
Cohesion: 0.10
Nodes (19): Deps, FunctionDeps, functionDriver, inspected, operation, Tag, buildSettings(), grantsJSON() (+11 more)

### Community 6 - "gobuild_test.go"
Cohesion: 0.10
Nodes (46): options, ask(), driverEnv(), gitUserName(), parseExtraTags(), runApply(), runCost(), main() (+38 more)

### Community 7 - "confine.Root"
Cohesion: 0.12
Nodes (14): Module, checkGCPSourceZip(), checkMarkerEntry(), TestCheckGCPSourceZipMarker(), writeEntriesZip(), checkTree(), exists(), ReadModule() (+6 more)

### Community 8 - "Open"
Cohesion: 0.14
Nodes (16): architectureIn(), DeclaredArchitecture(), ProjectName(), Open(), TestAnAbsoluteLinkInsideTheRootIsRefusedAndNamed(), TestReadDirIsSortedByName(), TestReadsInsideAndRejectsLinksOutside(), TestWriteFileAtomic() (+8 more)

### Community 9 - "pyfront/scan.go"
Cohesion: 0.16
Nodes (9): addUnique(), enclosingClass(), firstParam(), localFunc(), sortedKeys(), EnvUse, EnvVar, pathVar (+1 more)

### Community 10 - "vercel_test.go"
Cohesion: 0.29
Nodes (9): TestVercelBoundsTheResponseAndRefusesRedirects(), TestVercelCursorThatDoesNotAdvanceFails(), TestVercelErrorsNameTheCallButNotTheTokenOrQuery(), TestVercelListsWithPageSizeAndFollowsTheCursor(), TestVercelRemoveToleratesAVanishedRecord(), TestVercelTeamScopesCallsByIDThenSlug(), TestVercelTokenComesFromTheEnvironmentAndIsRequired(), TestVercelUnexpectedListBodyFails() (+1 more)

### Community 11 - "options.go"
Cohesion: 0.15
Nodes (24): checkSecrets(), cacheControlRules(), corsRules(), gcsCorsRules(), idList(), inRange(), integerBetween(), jsonStrings() (+16 more)

### Community 12 - "gofront/scan.go"
Cohesion: 0.18
Nodes (8): EnvUse, EnvVar, SecretUse, span, addUnique(), isDeclaration(), isPureStd(), unparen()

### Community 13 - "apigateway_test.go"
Cohesion: 0.15
Nodes (40): fakeGoogle, gatewayWorld, gatewayNamesFor(), openAPIDocument(), operationID(), pathParameter(), adopt(), adoptWorld() (+32 more)

### Community 14 - "pyfront/node.go"
Cohesion: 0.19
Nodes (8): convert(), firstSyntaxError(), newSpend(), parseSource(), position(), budget, syntaxError, Unsupported

### Community 15 - ".foldNode"
Cohesion: 0.33
Nodes (5): errNotConstOr(), newBudget(), stringValue(), unescape(), value

### Community 16 - "Config"
Cohesion: 0.18
Nodes (5): Config, DNSZone, Endpoints(), site(), TestEndpointsListTheGCPGatewayAsTheAPI()

### Community 17 - ".converge"
Cohesion: 0.09
Nodes (17): clients, cloudFrontDriver, fakeContext, foundDistribution, contains(), load(), TestClientOfCachesPerRegion(), clientOf() (+9 more)

### Community 18 - "s3_test.go"
Cohesion: 0.13
Nodes (42): s3Driver, TestS3AdoptIsNilWhenTheBucketIsMissing(), apiErr(), awsString(), newHarness(), obj(), createBucketError(), specOptions() (+34 more)

### Community 19 - "decl_test.go"
Cohesion: 0.40
Nodes (9): awsCert(), newEdgeValidator(), TestCDNDeclValidate(), TestEdgeClaims(), TestRouterCDNDeclValidate(), TestRouterCDNResolver(), TestServedHost(), TestValidateRouterCert() (+1 more)

### Community 20 - "Binding"
Cohesion: 0.19
Nodes (8): firstIdentifier(), isLiteral(), isScopeNode(), Binding, bindKind, Ref, refKind, Scope

### Community 24 - "secrets_test.go"
Cohesion: 0.11
Nodes (39): CheckEnvFileIgnored(), CheckEnvironment(), Groups(), Region(), Set(), Status(), basic(), binding() (+31 more)

### Community 26 - "sitesync.go"
Cohesion: 0.08
Nodes (33): gcsDriver, gcsTarget, accessPrevention(), corsOf(), locationOf(), manifestOutputs(), sameJSON(), siteMetadata() (+25 more)

### Community 27 - ".Update"
Cohesion: 0.21
Nodes (10): differences(), optionString(), outputsOf(), outputString(), wantedOf(), client, database, Deps (+2 more)

### Community 28 - "golang_test.go"
Cohesion: 0.11
Nodes (50): TestGoLoopDetection(), gcpGoProject(), gcpGoSource(), TestGoOnGCPDefaultsTheRuntimeAndEntryPoint(), TestGoOnGCPIsAForeignSourceFunction(), TestGoOnGCPRefusals(), TestGoRuntimeAndEntryPointNeedProviderGCP(), NewGo() (+42 more)

### Community 29 - "callgraph.go"
Cohesion: 0.17
Nodes (16): StoreCall, Call, Graph, pair, siteRecord, cyclic(), nodes(), sortPositions() (+8 more)

### Community 30 - "index_test.go"
Cohesion: 0.17
Nodes (24): stubDriver, NewDrivers(), desired(), newFake(), outputsMap(), serveNeon(), stored(), TestAdoptKeepsExistingProjectAndReportsDifferences() (+16 more)

### Community 31 - "RecordType"
Cohesion: 0.30
Nodes (5): vercelDriver, vercelRecord, RelativeName(), TestConformanceVercel(), vercelRecordName()

### Community 32 - "github.com/aws/aws-sdk-go-v2/service/s3.Options"
Cohesion: 0.06
Nodes (3): BucketPolicyAPI, S3API, checkBucketAbsent()

### Community 33 - "adopt_core_test.go"
Cohesion: 0.22
Nodes (9): noWrites(), TestCertificateAdoptPicksTheIssuedOneThatExpiresLast(), TestLambdaAdoptExportsTheRolePolicies(), TestLambdaAdoptIsNilWhenTheFunctionIsMissing(), TestS3AdoptExportsThePolicyWithoutCDNStatements(), TestSafeNameReplacesEachUTF16Unit(), TestScheduleAdoptIsNilWhenMissingAndRefusesAForeignARN(), TestScheduleAdoptRecordsAnExistingRule() (+1 more)

### Community 35 - "Project"
Cohesion: 0.29
Nodes (4): Artifact, newCall, Project, Router

### Community 36 - "NewProject"
Cohesion: 0.06
Nodes (51): TestFrontendForPicksTheLanguageByExtension(), frontendFor(), Options, Result, TestAmbientMergesAreNotRead(), TestAugmentedGenericInterfacesAreNotRead(), TestGenericsInNamespacesAreNotRead(), TestLibraryGenericTypesStayUnread() (+43 more)

### Community 37 - "pyfront/read.go"
Cohesion: 0.18
Nodes (11): unsupported(), isNone(), args, Artifact, Blob, Event, newCall, Route (+3 more)

### Community 38 - "Model"
Cohesion: 0.04
Nodes (37): BlobDecl, Bus, Cache, CertDecl, CronDecl, Foreign, Function, IncludeFile (+29 more)

### Community 39 - "Group"
Cohesion: 0.50
Nodes (3): open(), Group, GroupStatus

### Community 40 - "Project"
Cohesion: 0.23
Nodes (11): checkForbiddenImport(), dottedText(), forbiddenDotted(), Load(), parentName(), recoverTo(), refFor(), importBinding (+3 more)

### Community 42 - ".analyze"
Cohesion: 0.12
Nodes (18): foreignBlob, foreignBlobUse, foreignSecretStore, foreignSecretUse, foreignSetup, Input, Python, SecretDecl (+10 more)

### Community 43 - "gofront/load.go"
Cohesion: 0.12
Nodes (16): Event, fieldDecl, File, limited, method, Package, Route, Schedule (+8 more)

### Community 44 - "testing.T"
Cohesion: 0.05
Nodes (62): TestUsageListsEveryParsedOption(), TestBlobOperationsMatchThePackage(), TestLoadStopsAtTheDeadline(), TestAliasesOfLibraryTypesStayQuiet(), TestAssertedPartialObjectsCanStandForLibraryInterfaces(), TestCallableLibraryInterfacesStayQuiet(), TestCallableLibraryWrappersAreMarked(), TestEighthReviewCasesKeepTheirNotices() (+54 more)

### Community 45 - "github.com/elaous/cloudgear/cli/internal/jsonx.Value"
Cohesion: 0.11
Nodes (19): PolicyDecl, TestPolicyDeclDuplicatesAndWarnings(), assertPolicyDocument(), assertPolicyName(), broadStatements(), bucketWildcard(), filled(), finiteJSON() (+11 more)

### Community 47 - "Frontend"
Cohesion: 0.10
Nodes (5): Frontend, Go, TypeScript, ProjectName(), projectName()

### Community 48 - "go_pkg_strings"
Cohesion: 0.05
Nodes (52): BusDecl, EnvUse, EnvVar, TriggerDecl, Unsupported, Tag, Tagger, TagInput (+44 more)

### Community 49 - "cloudfront_adopt.go"
Cohesion: 0.09
Nodes (50): behavior, attachedBehavior, attachedOrigin, cdnBehavior, cdnSpec, distributionInputs, functionOrigin, jsonMap (+42 more)

### Community 50 - "edge_test.go"
Cohesion: 0.06
Nodes (74): harness, TestCloudFrontAdoptByARNChecksTheAliases(), TestCloudFrontAdoptIsNilWhenNoDistributionAnswersToTheDomain(), TestCertificateAdoptIsNilWithoutAMatchAndRecordsADifferentKey(), TestLambdaAdoptRefusesAContainerImage(), TestLambdaAdoptRefusesAnARNOfAnotherFunction(), TestS3AdoptSaysWhenTheBucketIsNotReadable(), apiCDN() (+66 more)

### Community 51 - ".resolve"
Cohesion: 0.28
Nodes (3): resolved, envName(), envReferenceText()

### Community 55 - "Expand"
Cohesion: 0.09
Nodes (31): origin, Result, block(), insert(), originsOf(), Sync(), cdnState(), TestInsertAddsBlocksToTheMatchingBlock() (+23 more)

### Community 56 - "desired.go"
Cohesion: 0.13
Nodes (39): attachedSpec(), capability(), checkCloudFunctionSource(), databaseEnv(), DesiredEntries(), gcpSourceRuntimeList(), globMatches(), idOf() (+31 more)

### Community 57 - "Project"
Cohesion: 0.05
Nodes (47): declarationFor(), dependsOn(), hasScript(), indirectRequire(), moduleSpecifiers(), accepts(), aliasLiteral(), argumentCount() (+39 more)

### Community 60 - "Node"
Cohesion: 0.12
Nodes (21): moduleSpecifiers(), runsOnLoad(), AllFunctionLikes(), declaresRouter(), FunctionLikes(), isDeclarationOnly(), isEnvAccess(), isGuardBranch() (+13 more)

### Community 61 - "Node"
Cohesion: 0.15
Nodes (10): asserted(), staticMember(), holdsData(), ownerNames(), parameterProperties(), plainLiteral(), classShape, fileShapes (+2 more)

### Community 62 - "Node"
Cohesion: 0.04
Nodes (78): accessFound, Analyzer, buildKind, certResolver, eventMethod, EventTrigger, loaderRead, loaderReading (+70 more)

### Community 63 - "graph/graph.go"
Cohesion: 0.14
Nodes (28): Edge, Graph, Kind, Node, placed, Style, drawEdge(), drawLegend() (+20 more)

### Community 64 - "config.pb.go"
Cohesion: 0.09
Nodes (8): file_cloudgear_config_v1_config_proto_init(), init(), file_cloudgear_v1_dns_proto_init(), init(), Env, Env_Value, Env_ValueFrom, isEnv_Source

### Community 65 - "types.go"
Cohesion: 0.20
Nodes (20): API, AttachedBehavior, AttachedOrigin, Bundle, CDN, Certificate, DNS, Env (+12 more)

### Community 68 - "generateWith"
Cohesion: 0.09
Nodes (29): carriedOrigins, TestFitName(), fitName(), serviceAccountIdFor(), TestLoopNoticesNameEachCallInALoop(), runtimeOf(), blobEnvVar(), cacheEnvVar() (+21 more)

### Community 70 - "google.golang.org/protobuf/runtime/protoimpl.MessageState"
Cohesion: 0.09
Nodes (3): AttachedBehavior, EventTrigger, QuerySchedule

### Community 72 - "message"
Cohesion: 0.22
Nodes (7): decoder, message, jsonObject(), options(), text(), truthy(), Value

### Community 73 - "Dns"
Cohesion: 0.10
Nodes (3): file_cloudgear_v1_dns_proto_rawDescGZIP(), Dns, DnsProvider

### Community 75 - "S3Store"
Cohesion: 0.18
Nodes (5): NewS3Store(), TestEndpoints(), TestForceUnlock(), S3Options, S3Store

### Community 76 - "capability.go"
Cohesion: 0.22
Nodes (13): validateOptions(), BlobStoreOf(), Capability(), CheckProvider(), lookupOption(), ProviderOfType(), toKV(), validate() (+5 more)

### Community 79 - "main_test.go"
Cohesion: 0.18
Nodes (24): golden, result, resolvedVersion(), build(), compare(), loadGoldens(), runCLI(), stateCaseName() (+16 more)

### Community 81 - ".Reference"
Cohesion: 0.06
Nodes (17): loaded, reached, declaredNameOf(), functionNode(), isFunction(), plainFunction(), plainDeclarator(), traceableExport() (+9 more)

### Community 82 - "analyzeFiles"
Cohesion: 0.19
Nodes (20): analyzeFiles(), TestResultsAndClassBasesAreNeverHalfRead(), usedResources(), TestCallsOnValuesOfAKnownClass(), TestCallsReachImplementationsAndOverrides(), TestCircularTypeofDoesNotCrash(), TestDataMembersAreNotExpanded(), TestErrorSubclassesAreNotSubclassesOfEverything() (+12 more)

### Community 85 - "s3store_test.go"
Cohesion: 0.23
Nodes (15): backups(), classifiedFor(), stateWith(), TestDifferingLocalCopyIsBackedUp(), TestErrorHints(), TestHintedErrorsAreClean(), TestLoadSave(), TestLocalCopyWithTheSameContentIsNotBackedUp() (+7 more)

### Community 87 - "tsfront/lazy.go"
Cohesion: 0.20
Nodes (19): loaderCall, requiredSpecifiers(), allElements(), allSlot(), firstPattern(), importedNames(), IsRequire(), loadedModule() (+11 more)

### Community 88 - "cron.go"
Cohesion: 0.23
Nodes (14): cronField, Declined, checkEventBridgeCron(), mapCron(), normalizeCron(), cronFieldValue(), expandDaysOfWeek(), isASCII() (+6 more)

### Community 93 - "Config"
Cohesion: 0.18
Nodes (15): SecretBinding, Assumptions, estimator, FunctionCost, Line, Part, PriceBook, Report (+7 more)

### Community 98 - "newDNS"
Cohesion: 0.15
Nodes (16): Dns, DNSDecl, adder, BlobAccesses(), TestDNSDeclSuccess(), asciiOnly(), defaultZone(), isWithinZone() (+8 more)

### Community 100 - "s3store.go"
Cohesion: 0.12
Nodes (21): defaultHolder(), DescribeLock(), newID(), parseLockInfo(), newStore(), TestConcurrentReleaseRunsOnce(), testLocation(), TestLock() (+13 more)

### Community 101 - "State"
Cohesion: 0.10
Nodes (25): assertNoUnsavedState(), findUnsavedStates(), printDeployed(), saver(), shown(), uniqueUnsavedFile(), writeEndpoints(), output() (+17 more)

### Community 103 - "OptionalString"
Cohesion: 0.16
Nodes (15): CacheDecl, CacheRuleDecl, CorsRuleDecl, InstanceDecl, NetworkDecl, OptionalNumber, OptionalString, OptionalStrings (+7 more)

### Community 105 - "inHandler"
Cohesion: 0.20
Nodes (21): reviewCase, analyzeHandler(), grants(), inHandler(), TestDefaultFunctionsQuotedExportsAndNamespacedBuses(), TestLazyLoadsGrantWhatStaticImportsDo(), TestLazyLoadsThatEscape(), TestLazyLoadTimeCode() (+13 more)

### Community 106 - "context.Context"
Cohesion: 0.11
Nodes (16): GatewayDeps, gatewayDriver, gatewayNames, gatewayOperation, gatewayResource, adoptedAccount(), apiPath(), configSuffix() (+8 more)

### Community 107 - "DesiredEntries"
Cohesion: 0.18
Nodes (16): Decode(), TestMailerBlockDecodesWithTokenAndRegion(), TestManagedZoneIsPlannedBeforeItsIdentity(), TestZoneDeclaredTwiceIsOneBlockAndUnflaggedDeclarationsJoinIt(), gatewayConfig(), TestGCPAPIBlockDecodesAndPlans(), TestGCPAPIIsAnApiGatewayEntryThatDependsOnItsFunctions(), TestGCPAPIRefusals() (+8 more)

### Community 108 - "site/validate.go"
Cohesion: 0.19
Nodes (14): TestWebSiteDeclWithCorsAndFiles(), cacheMatches(), stringsValue(), AssertCorsRules(), assertGlobs(), AssertSiteFiles(), AssertWebSiteDocuments(), hasWhitespace() (+6 more)

### Community 109 - "File"
Cohesion: 0.16
Nodes (10): fakeBundles, File, Reader, BundleReader, zipBundles, hashContents(), includedPath(), readRegular() (+2 more)

### Community 111 - "Decl"
Cohesion: 0.13
Nodes (15): Blob, Decl, declKind, SecretStore, Setup, foreignNameOf(), gcpRuntimeList(), gcpSourceSettings() (+7 more)

### Community 113 - "estimate_test.go"
Cohesion: 0.25
Nodes (15): Data, FunctionData, counts(), defaults(), estimate(), lambda(), TestAlwaysOnResourcesCostAMonth(), TestAStaleGraphIsRefused() (+7 more)

### Community 114 - "loadCorpus"
Cohesion: 0.22
Nodes (10): compareEnv(), loadCorpus(), TestAccessIdentitiesMatchTheTypeChecker(), TestCallIdentitiesMatchTheTypeChecker(), TestEnvUseMatchesTheTypeChecker(), TestEnvUseOfEveryFunctionMatchesTheTypeChecker(), TestReferencesMatchTheTypeChecker(), corpus (+2 more)

### Community 115 - "credentials"
Cohesion: 0.13
Nodes (13): Options, credentials, lazyTransport, Create(), TestCreateBuildsTheVercelDriver(), getenv(), factory(), regionFor() (+5 more)

### Community 116 - "route53Driver"
Cohesion: 0.31
Nodes (5): route53Driver, quoteTXT(), withTrailingDot(), TestRoute53FindsWildcardStoredAsOctalEscape(), TestRoute53UpsertGetAndRemove()

### Community 117 - "RecordType"
Cohesion: 0.18
Nodes (11): fakeDNS, Driver, Record, RecordType, newRoute53Driver(), newVercelDriver(), vercelDistinct(), vercelFormat() (+3 more)

### Community 118 - ".call"
Cohesion: 0.27
Nodes (5): gandiDriver, TestGandiBoundsResponseAndHasTimeout(), TestGandiDriverUsesRelativePathsAndTreatsMissingAsAbsent(), gandiFormat(), newGandiDriver()

### Community 120 - "Value"
Cohesion: 0.25
Nodes (3): Bool, Number, String

### Community 121 - "bundles_test.go"
Cohesion: 0.43
Nodes (8): NewReader(), setup(), TestReadBundleRefusesAbsoluteBundlePath(), TestReadBundleRefusesBundleOutsideConfigDir(), TestReadBundleRefusesLinkedFiles(), TestReadBundleRejectsChangedContent(), TestReadBundleRejectsEscapingInclude(), TestReadBundleVerifiesHashAndKeepsIncludedFiles()

### Community 122 - ".mirror"
Cohesion: 0.23
Nodes (8): entryCount(), exists(), readLocal(), sameState(), sha256Hex(), TestFailedBackupKeepsTheLocalState(), TestLocalEntriesWithAnEmptyRemote(), TestPull()

### Community 123 - "book.go"
Cohesion: 0.46
Nodes (6): priceBook(), Book, Default(), keys(), Parse(), TestABookMustPriceEverything()

### Community 124 - "config/validate.go"
Cohesion: 0.39
Nodes (7): checkSecretPath(), allDots(), AssertS3BucketName(), assertS3BucketName(), assertSecretName(), parseSecretPath(), validName()

### Community 128 - "foreignRoute"
Cohesion: 0.40
Nodes (4): foreignEvent, foreignRoute, foreignSchedule, foreignScheduleOf()

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/cli`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 423 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **26 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Project` connect `Project` to `NewProject`, `Frontend`, `go_pkg_strings`, `.resolve`, `Node`, `Node`, `Node`, `.Reference`, `tsfront/lazy.go`, `Identity`?**
  _High betweenness centrality (0.045) - this node is a cross-community bridge._
- **What connects `github.com/elaous/cloudgear/cli` to the rest of the system?**
  _1 weakly-connected nodes found - possible missing edges._
- **Should `walker` be split into smaller, more focused modules?**
  _Cohesion score 0.1195436507936508 - nodes in this community are weakly interconnected._
- **Why does `Model` connect `Model` to `Certificate`, `python_test.go`, `decl_test.go`, `golang_test.go`, `NewProject`, `.analyze`, `github.com/elaous/cloudgear/cli/internal/jsonx.Value`, `go_pkg_strings`, `Node`, `generateWith`, `analyzeFiles`, `newDNS`, `OptionalString`, `inHandler`, `Decl`, `.validate`?**
  _High betweenness centrality (0.039) - this node is a cross-community bridge._
- **Should `python_test.go` be split into smaller, more focused modules?**
  _Cohesion score 0.08035714285714286 - nodes in this community are weakly interconnected._
- **Why does `Analyzer` connect `Node` to `Model`, `go_pkg_strings`, `.resolve`, `Project`, `.Reference`, `tsfront/lazy.go`?**
  _High betweenness centrality (0.036) - this node is a cross-community bridge._
- **Should `functionDriver` be split into smaller, more focused modules?**
  _Cohesion score 0.09795918367346938 - nodes in this community are weakly interconnected._