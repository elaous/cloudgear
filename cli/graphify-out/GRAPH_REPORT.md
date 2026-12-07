# Graph Report - cli  (2026-12-07)

## Corpus Check
- 274 files · ~254,602 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 7 file(s) not represented in the graph (top: .cdn 2, .prototxt 2, .warnings 2)

## Summary
- 4742 nodes · 18570 edges · 146 communities (106 shown, 40 thin omitted)
- Extraction: 82% EXTRACTED · 18% INFERRED · 0% AMBIGUOUS · INFERRED: 3272 edges (avg confidence: 0.84)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `6d05e2a3`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- go_pkg_strings
- google.golang.org/protobuf/reflect/protoreflect.Message
- context.Context
- Project
- edge_test.go
- extra_data_test.go
- DesiredEntry
- Node
- testing.T
- Analyzer
- github.com/aws/aws-sdk-go-v2/service/route53.Options
- BlobStoreWebSite
- FunctionRouter_Route
- github.com/aws/aws-sdk-go-v2/service/apigatewayv2.Options
- Object
- secrets_cdn_test.go
- .do
- .readRoutes
- State
- github.com/aws/aws-sdk-go-v2/service/s3.Options
- glob.go
- github.com/aws/aws-sdk-go-v2/service/secretsmanager.Options
- go_pkg_reflect
- Cdn
- .create
- wire.go
- clients
- fakeCloud
- Entry
- .logf
- S3Store
- google.golang.org/protobuf/reflect/protoreflect.EnumNumber
- build
- Function
- lambda_test.go
- storage_api.go
- s3store_test.go
- Model
- s3api_test.go
- Plan
- gcp/fake_test.go
- FunctionRouter
- github.com/aws/aws-sdk-go-v2/service/ec2.Options
- github.com/aws/aws-sdk-go-v2/service/ecr.Options
- github.com/aws/aws-sdk-go-v2/service/elasticache.Options
- github.com/aws/aws-sdk-go-v2/service/rds.Options
- DesiredEntries
- SecretStore
- eventsHarness
- isCode
- bundle/bundle.go
- permissions.go
- github.com/aws/aws-sdk-go-v2/service/dynamodb.Options
- github.com/aws/aws-sdk-go-v2/service/kinesis.Options
- Config
- message
- Value
- hold_test.go
- github.com/aws/aws-sdk-go-v2/service/eventbridge.Options
- GenerateWith
- MarshalCompact
- Mailer
- Table
- analyze/analyze.go
- Config
- Function
- Parse
- secrets_test.go
- Frontend
- .converge
- Api
- obj
- File
- policy_test.go
- .ensure
- capability.go
- mailer/app.ts
- Dns
- .overwritten
- main_test.go
- providers/options.go
- Dns
- .Update
- ACMAPI
- .ensure
- SESv2API
- memoryBucket
- Cert
- cron.go
- Create
- Policy
- routes.go
- .Adopt
- CloudFrontAPI
- buildDistributionConfig
- routefunction.go
- bundle.ts
- Mailer
- policyfiles.go
- newHarness
- functionEnv
- Dump
- edgeID
- baseDeps
- .isValue
- .message
- BucketPolicyAPI
- EventProvider
- names.go
- localenv_test.go
- newDNS
- fakeCDN
- saver
- envfile.go
- fakeCloudFront
- factory
- JSOrder
- resolveDatabases
- .isValue
- siteMetadata
- siteSpec
- AssertSiteFiles
- foundCertificate
- NewReader
- TableDecl
- format
- classified
- BusDecl
- grantsFailed
- hinted
- assertMultipart
- github.com/elaous/cloudgear/cli

## God Nodes (most connected - your core abstractions)
1. `Node` - 220 edges
2. `Analyzer` - 131 edges
3. `DesiredEntry` - 128 edges
4. `DriverContext` - 111 edges
5. `Object` - 107 edges
6. `Outputs` - 98 edges
7. `Entry` - 90 edges
8. `Out()` - 82 edges
9. `fakeCloud` - 82 edges
10. `dataHarness()` - 73 edges

## Surprising Connections (you probably didn't know these)
- `runImport()` --calls--> `assertNoUnsavedState()`  [INFERRED]
  cli/cmd/cloudgear/import.go → cli/cmd/cloudgear/apply.go
- `runImport()` --calls--> `saver()`  [INFERRED]
  cli/cmd/cloudgear/import.go → cli/cmd/cloudgear/apply.go
- `TestApplyThenDestroyWithFakeDriver()` --calls--> `runApply()`  [INFERRED]
  cli/cmd/cloudgear/apply_test.go → cli/cmd/cloudgear/apply.go
- `Hold()` --calls--> `warn()`  [INFERRED]
  cli/internal/statestore/hold.go → cli/cmd/cloudgear/import.go
- `importThings()` --calls--> `IsBlobType()`  [EXTRACTED]
  cli/cmd/cloudgear/import.go → cli/internal/providers/capability.go

## Import Cycles
- 2-file cycle: `cli/internal/permissions/permissions.go -> cli/internal/plan/permissions_oracle_test.go -> cli/internal/permissions/permissions.go`
- 2-file cycle: `cli/internal/permissions/permissions_test.go -> cli/internal/plan/permissions_oracle_test.go -> cli/internal/permissions/permissions_test.go`

## Communities (146 total, 40 thin omitted)

### Community 0 - "go_pkg_strings"
Cohesion: 0.06
Nodes (41): blobCase, Mailer, TriggerDecl, Adopter, lifecycleRule, orderedTargets, Factory, result (+33 more)

### Community 1 - "google.golang.org/protobuf/reflect/protoreflect.Message"
Cohesion: 0.02
Nodes (21): file_cloudgear_config_v1_config_proto_init(), file_cloudgear_config_v1_config_proto_rawDescGZIP(), EventTrigger, SecretRef, init(), EventTrigger, AttachedBehavior, AttachedOrigin (+13 more)

### Community 2 - "context.Context"
Cohesion: 0.04
Nodes (53): Driver, fakeStore, memoryStore, secretsManagerStore, ssmStore, cdnDriver, cdnNames, certificateDriver (+45 more)

### Community 3 - "Project"
Cohesion: 0.05
Nodes (26): TopLevel(), TopLevelAt(), aliasLiteral(), memberKey(), sameShape(), staticMember(), TestReferencesMatchTheTypeChecker(), collectAmbient() (+18 more)

### Community 4 - "edge_test.go"
Cohesion: 0.08
Nodes (85): listing(), TestCloudFrontAdoptByARNChecksTheAliases(), TestCloudFrontAdoptIsNilWhenNoDistributionAnswersToTheDomain(), TestCloudFrontAdoptKeepsAttachedOriginsAndNotesWhatApplyDrops(), TestCloudFrontAdoptRecognisesADistributionThatAlreadyMatches(), noWrites(), TestCertificateAdoptIsNilWithoutAMatchAndRecordsADifferentKey(), TestCertificateAdoptPicksTheIssuedOneThatExpiresLast() (+77 more)

### Community 5 - "extra_data_test.go"
Cohesion: 0.08
Nodes (79): noTagCalls(), TestDynamoDBAdoptIsNilWhenMissingOrDeleting(), TestDynamoDBAdoptNotesAnUnusableTable(), TestDynamoDBAdoptNotesKeysThatCannotChange(), TestDynamoDBAdoptNotesWhatApplyWillChange(), TestDynamoDBAdoptRecordsAMatchingTable(), TestDynamoDBAdoptStripsAllowDestroyOnACleanMatch(), TestDynamoDBAdoptTTLMismatchCannotChangeInPlace() (+71 more)

### Community 6 - "DesiredEntry"
Cohesion: 0.07
Nodes (33): Adopted, AdoptHint, byDomain, Driver, DriverContext, fake, fakeAdopter, Outputs (+25 more)

### Community 7 - "Node"
Cohesion: 0.07
Nodes (42): exportTarget, resolved, Store, tallies, tally, firstParameter(), plainMethod(), undecodable() (+34 more)

### Community 8 - "testing.T"
Cohesion: 0.04
Nodes (79): newImportRig(), TestImportAllAdoptsEverythingFound(), TestImportNamedResourceUsesTheDriverAndSaves(), TestImportOfABucketByARNRoutesToTheMatchingResource(), TestImportOfAConfigBucketRecordsItWithoutAskingTheCloud(), TestImportRejectsBadFlagCombinations(), TestImportReportsPolicyFilesThatEscapeAfterSaving(), TestImportSavesBeforeWritingPolicyFiles() (+71 more)

### Community 9 - "Analyzer"
Cohesion: 0.09
Nodes (20): accessFound, Analyzer, SecretDecl, storePolicy, Zone, arguments(), propName(), stringLiteral() (+12 more)

### Community 10 - "github.com/aws/aws-sdk-go-v2/service/route53.Options"
Cohesion: 0.06
Nodes (18): fakeDNS, fakeRoute53, harness, Route53API, fakeRoute53, gandiDriver, memoryDriver, Record (+10 more)

### Community 11 - "BlobStoreWebSite"
Cohesion: 0.03
Nodes (8): file_cloudgear_v1_blob_proto_rawDescGZIP(), BlobProvider, BlobStore, BlobStoreWebSite, CacheControlRule, CorsMethod, CorsRule, SiteFiles

### Community 12 - "FunctionRouter_Route"
Cohesion: 0.04
Nodes (7): file_cloudgear_v1_function_router_proto_rawDescGZIP(), SecretBinding, Access, FunctionRouter_Route, ResponseKind, RouteMethod, ScheduleRule

### Community 14 - "Object"
Cohesion: 0.08
Nodes (54): apiSpec, functionSpec, permissionSpec, policySpec, routeSpec, s3Driver, SecretBinding, broadStatements() (+46 more)

### Community 15 - "secrets_cdn_test.go"
Cohesion: 0.07
Nodes (60): options, ask(), driverEnv(), gitUserName(), parseExtraTags(), runApply(), TestBuildDriversForUnknownProviderSaysSo(), runDumpDistributions() (+52 more)

### Community 17 - ".readRoutes"
Cohesion: 0.07
Nodes (29): CronDecl, eventMethod, EventTrigger, pathCall, Policy, Schedule, ScheduleDecl, scheduledMethod (+21 more)

### Community 18 - "State"
Cohesion: 0.09
Nodes (57): AdoptResult, ARN, Drivers, Options, printDeployed(), bucketOfARN(), importBucket(), importedAs() (+49 more)

### Community 19 - "github.com/aws/aws-sdk-go-v2/service/s3.Options"
Cohesion: 0.06
Nodes (9): corsRule, S3API, s3Target, siteSettings, TestDeleteKeysBatchesAndReportsFailures(), TestS3WebsiteWithoutIndexDefaultsToIndexHTML(), applySite(), normalizeRules() (+1 more)

### Community 20 - "glob.go"
Cohesion: 0.07
Nodes (53): cacheMatches(), rulesOf(), syncSiteFiles(), DiffSite(), Fingerprint(), ReadFiles(), Remove(), Rules() (+45 more)

### Community 21 - "github.com/aws/aws-sdk-go-v2/service/secretsmanager.Options"
Cohesion: 0.07
Nodes (14): fakeSSM, SSMAPI, TestSecretsManagerReadsListsAndCreatesWhatItCannotUpdate(), TestSSMReadsWithDecryptionListsByPathAndWritesSecureStrings(), isDirectChild(), fakeSM, fakeSSM, Memory (+6 more)

### Community 22 - "go_pkg_reflect"
Cohesion: 0.11
Nodes (29): file_cloudgear_v1_blob_proto_init(), init(), file_cloudgear_v1_cache_proto_init(), init(), file_cloudgear_v1_cdn_proto_init(), init(), file_cloudgear_v1_cert_proto_init(), init() (+21 more)

### Community 23 - "Cdn"
Cohesion: 0.05
Nodes (8): file_cloudgear_v1_cdn_proto_rawDescGZIP(), Cdn, file_cloudgear_v1_options_proto_rawDescGZIP(), CdnProvider, Intent, isCdn_Origin, MethodRouting, PriceClass

### Community 24 - ".create"
Cohesion: 0.09
Nodes (19): lambdaDriver, ParsedArn, expectArn(), parseArn(), TestParseArn(), derefString(), lastSegment(), handlerOf() (+11 more)

### Community 25 - "wire.go"
Cohesion: 0.07
Nodes (37): Check, dnsError, Lookup, oracleCase, response, scripted, wireLookup, Format() (+29 more)

### Community 26 - "clients"
Cohesion: 0.09
Nodes (23): clients, elastiCacheDriver, foundCache, rdsDriver, rdsWanted, ResolvedNetwork, contains(), clientOf() (+15 more)

### Community 27 - "fakeCloud"
Cohesion: 0.08
Nodes (3): fakeCloud, fakeIAM, IAMAPI

### Community 28 - "Entry"
Cohesion: 0.10
Nodes (14): Protector, view, fakeContext, instanceDriver, liveInstance, route53ZoneDriver, noContext, destroyAllowed() (+6 more)

### Community 29 - ".logf"
Cohesion: 0.10
Nodes (16): apiGatewayDriver, certificateDriver, certificateSpec, sesDriver, sesSpec, SecretRef, apiGatewayIgnoreMissing(), arnPart() (+8 more)

### Community 30 - "S3Store"
Cohesion: 0.11
Nodes (17): writeEndpoints(), WriteFileAtomic(), relative(), Run(), sameDir(), defaultHolder(), DescribeLock(), exists() (+9 more)

### Community 31 - "google.golang.org/protobuf/reflect/protoreflect.EnumNumber"
Cohesion: 0.05
Nodes (7): file_cloudgear_v1_cache_proto_rawDescGZIP(), file_cloudgear_v1_network_proto_rawDescGZIP(), Cache, CacheEngine, CacheProvider, CacheSize, Network

### Community 32 - "build"
Cohesion: 0.06
Nodes (33): Env, Factory, Tag, Tagger, TagInput, Tags, TestApplyThenDestroyWithFakeDriver(), credentials (+25 more)

### Community 34 - "lambda_test.go"
Cohesion: 0.16
Nodes (41): TestLambdaAdoptIsNilWhenTheFunctionIsMissing(), TestLambdaAdoptRefusesAnARNOfAnotherFunction(), num(), strArray(), baseOutputs(), currentOf(), fnEntry(), fnSpec() (+33 more)

### Community 35 - "storage_api.go"
Cohesion: 0.08
Nodes (13): Binding, Bucket, Condition, failingBucket, failingStorage, missingBucket, missingStorage, Policy (+5 more)

### Community 36 - "s3store_test.go"
Cohesion: 0.13
Nodes (40): Serialize(), newFake(), ReadRemoteMarker(), writeMarker(), ParseS3Location(), parseLockInfo(), backups(), classifiedFor() (+32 more)

### Community 37 - "Model"
Cohesion: 0.06
Nodes (26): API, BlobDecl, Bus, Cache, CDN, Database, Foreign, Function (+18 more)

### Community 38 - "s3api_test.go"
Cohesion: 0.08
Nodes (19): load(), classify(), NewSDK(), s3Error(), sdkAgainst(), TestSDKErrorsMapToSentinels(), TestSDKFollowsA400WithARegionHeader(), TestSDKFollowsARegionRedirect() (+11 more)

### Community 39 - "Plan"
Cohesion: 0.07
Nodes (37): origin, Result, block(), insert(), originsOf(), Sync(), cdnState(), TestInsertAddsBlocksToTheMatchingBlock() (+29 more)

### Community 40 - "gcp/fake_test.go"
Cohesion: 0.14
Nodes (30): call, fakeGoogle, reply, route, NewMemoryDriver(), functionAdopter(), TestFunctionAdoptIsNilWhenMissingAndRefusesAFailedFunction(), TestFunctionAdoptRecordsAnActiveFunction() (+22 more)

### Community 41 - "FunctionRouter"
Cohesion: 0.06
Nodes (4): Authentication, FunctionRouter, RouterMode, RouterProvider

### Community 46 - "DesiredEntries"
Cohesion: 0.12
Nodes (35): Certificate, DNS, Mailer, attachedSpec(), capability(), databaseEnv(), DesiredEntries(), globMatches() (+27 more)

### Community 47 - "SecretStore"
Cohesion: 0.07
Nodes (5): file_cloudgear_v1_secret_proto_rawDescGZIP(), SecretRef, SecretProvider, SecretService, SecretStore

### Community 48 - "eventsHarness"
Cohesion: 0.13
Nodes (33): TestScheduleAdoptIsNilWhenMissingAndRefusesAForeignARN(), TestScheduleAdoptRecordsAnExistingRule(), apiContext(), apiEntry(), apiHarness(), TestAPIGatewayCreate(), TestAPIGatewayDelete(), TestAPIGatewayDeleteKeepsForeignDNSAndDomain() (+25 more)

### Community 49 - "isCode"
Cohesion: 0.16
Nodes (12): AdoptFile, cloudFrontDriver, distributionTag(), sidOf(), withoutSid(), errCode(), errMessage(), ignoreCode() (+4 more)

### Community 50 - "bundle/bundle.go"
Cohesion: 0.16
Nodes (27): Include, Options, Request, Result, Route, Secrets, entrySource(), HashBundle() (+19 more)

### Community 51 - "permissions.go"
Cohesion: 0.17
Nodes (30): actionChange(), allLines(), desiredGrants(), detailChange(), diff(), Format(), functionLines(), grantID() (+22 more)

### Community 54 - "Config"
Cohesion: 0.11
Nodes (21): Config, DNSZone, validateOptions(), CheckEnvironment(), Groups(), open(), Region(), Set() (+13 more)

### Community 55 - "message"
Cohesion: 0.17
Nodes (11): decoder, message, jsonObject(), options(), text(), truthy(), allDots(), assertSecretName() (+3 more)

### Community 56 - "Value"
Cohesion: 0.11
Nodes (30): assertPolicyDocument(), filled(), finiteJSON(), jsTruthy(), jsUnits(), stringsValue(), exportTargets(), resolveExports() (+22 more)

### Community 57 - "hold_test.go"
Cohesion: 0.11
Nodes (15): Hold(), holdStore(), TestAnInterruptWhileTakingTheLockDoesNotLeaveItBehind(), TestHoldInterruptsOnceThenExits(), TestHoldReleaseGivesUpAfterTheTimeout(), TestHoldTakesAndReleasesTheLock(), TestHoldWithLocalStateHoldsNothing(), TestReadLock() (+7 more)

### Community 59 - "GenerateWith"
Cohesion: 0.11
Nodes (29): carriedOrigins, Options, Result, absolute(), bundleHashes(), TestGoBundlerMatchesTheRecordedBundleHashes(), blobEnvVar(), cacheEnvVar() (+21 more)

### Community 60 - "MarshalCompact"
Cohesion: 0.12
Nodes (26): TestRedactLeavesAConfigWithoutCustomHeadersAlone(), eventPattern(), adopter(), TestAdoptIsNilWhenMissingAndNotesADifferentRegion(), TestAdoptRecordsAMatchingProjectWithoutAllowDestroy(), NewDrivers(), desired(), newFake() (+18 more)

### Community 61 - "Mailer"
Cohesion: 0.08
Nodes (4): file_cloudgear_v1_mailer_proto_rawDescGZIP(), Mailer, DmarcPolicy, MailerProvider

### Community 62 - "Table"
Cohesion: 0.08
Nodes (4): file_cloudgear_v1_table_proto_rawDescGZIP(), Table, TableKeyType, TableProvider

### Community 63 - "analyze/analyze.go"
Cohesion: 0.10
Nodes (19): IncludeFile, JwtSettings, Route, routeSettings, Unsupported, BundleSpec, decoratesSignature(), firstUnits() (+11 more)

### Community 65 - "Function"
Cohesion: 0.13
Nodes (18): BundleReader, fakeBundles, File, Reader, Bundle, Env, EventTrigger, Function (+10 more)

### Community 66 - "Parse"
Cohesion: 0.10
Nodes (28): decodePolicyDocument(), jsonFile(), Marshal(), Parse(), TestJavaScriptKeyOrder(), TestParseErrors(), TestRoundTripKeepsLayout(), desiredText() (+20 more)

### Community 67 - "secrets_test.go"
Cohesion: 0.17
Nodes (27): CheckEnvFileIgnored(), basic(), binding(), put(), ref(), TestCheckEnvironmentAcceptsADNSTokenFromTheEnvironment(), TestCheckEnvironmentExplainsAListFailure(), TestCheckEnvironmentNamesTheMissingSecrets() (+19 more)

### Community 68 - "Frontend"
Cohesion: 0.11
Nodes (9): Frontend, Input, TypeScript, refused, frontendFor(), NewTypeScript(), projectName(), TestProjectName() (+1 more)

### Community 69 - ".converge"
Cohesion: 0.13
Nodes (15): eventRuleDriver, eventRuleSpec, scheduleDriver, scheduleSpec, busName(), eventBusStatementID(), eventTags(), failedMessage() (+7 more)

### Community 71 - "obj"
Cohesion: 0.18
Nodes (27): TestS3AdoptIsNilWhenTheBucketIsMissing(), TestServedFunctionsIncludesThePreviousSpec(), busEntry(), TestEventBusLifecycle(), newHarness(), obj(), bucketEntry(), bucketState() (+19 more)

### Community 72 - "File"
Cohesion: 0.13
Nodes (10): declaredNameOf(), functionNode(), wrappedDefaultExport(), bind(), newScope(), Binding, export, File (+2 more)

### Community 73 - "policy_test.go"
Cohesion: 0.13
Nodes (20): actionResources, secretContext, statement, TestMailAccessUsesTheMailerRegion(), accountOf(), TestAccountOf(), assertS3BucketName(), marshalPolicy() (+12 more)

### Community 74 - ".ensure"
Cohesion: 0.16
Nodes (7): dynamoDBDriver, tableWanted, dynamoTags(), keyDifferences(), tableOutputs(), tableWantedOf(), ttlText()

### Community 75 - "capability.go"
Cohesion: 0.15
Nodes (21): API, AttachedBehavior, AttachedOrigin, CDN, KV, QuerySchedule, Resource, intentsOf() (+13 more)

### Community 76 - "mailer/app.ts"
Cohesion: 0.11
Nodes (7): router, dns, mailer, orders, unused, dns, mailer

### Community 78 - ".overwritten"
Cohesion: 0.19
Nodes (20): attachedBehavior, attachedOrigin, cdnBehavior, cdnSpec, jsonMap, overwrite, TestManagedViewIgnoresTheSiteOriginIdAndHttpVersion(), attachedOf() (+12 more)

### Community 79 - "main_test.go"
Cohesion: 0.23
Nodes (18): golden, result, build(), compare(), loadGoldens(), runCLI(), stateCaseName(), TestCheckDNSMatchesTheRecordedOutput() (+10 more)

### Community 80 - "providers/options.go"
Cohesion: 0.20
Nodes (20): corsRules(), gcsCorsRules(), idList(), inRange(), integerBetween(), jsonStrings(), matchesPattern(), networkRules() (+12 more)

### Community 81 - "Dns"
Cohesion: 0.11
Nodes (3): file_cloudgear_v1_dns_proto_rawDescGZIP(), Dns, DnsProvider

### Community 82 - ".Update"
Cohesion: 0.24
Nodes (8): differences(), outputsOf(), wantedOf(), client, database, Deps, project, wanted

### Community 84 - ".ensure"
Cohesion: 0.25
Nodes (10): kinesisDriver, kinesisWanted, countText(), kinesisDifferences(), atoiOr0(), deletingError(), kinesisOutputs(), kinesisWantedOf() (+2 more)

### Community 86 - "memoryBucket"
Cohesion: 0.14
Nodes (6): gcsTarget, memoryBucket, memoryObject, memoryStorage, InBatches(), TestInBatchesStopsAfterAFailure()

### Community 87 - "Cert"
Cohesion: 0.12
Nodes (3): file_cloudgear_v1_cert_proto_rawDescGZIP(), Cert, CertProvider

### Community 88 - "cron.go"
Cohesion: 0.21
Nodes (15): cronField, Declined, checkEventBridgeCron(), mapCron(), normalizeCron(), cronFieldValue(), expandDaysOfWeek(), isASCII() (+7 more)

### Community 89 - "Create"
Cohesion: 0.12
Nodes (15): DNSFactory, Options, SecretStore, SetDNSFactory(), edgeDrivers(), Create(), TestCreateUsesMemoryDriverWhenAsked(), ResetMemory() (+7 more)

### Community 90 - "Policy"
Cohesion: 0.14
Nodes (3): file_cloudgear_v1_policy_proto_rawDescGZIP(), Policy, PolicyProvider

### Community 91 - "routes.go"
Cohesion: 0.24
Nodes (16): behaviorCount(), accepts(), addUnique(), Behaviors(), Conflicts(), covers(), GroupRoutes(), literalLength() (+8 more)

### Community 92 - ".Adopt"
Cohesion: 0.26
Nodes (9): ecrDriver, ecrWanted, canonicalPolicy(), ecrOutputs(), ecrWantedOf(), lifecyclePolicy(), tagsDiffer(), writtenByCloudgear() (+1 more)

### Community 93 - "CloudFrontAPI"
Cohesion: 0.18
Nodes (3): CloudFrontAPI, fakeCloudFront, invalidateDistribution()

### Community 94 - "buildDistributionConfig"
Cohesion: 0.15
Nodes (15): distributionInputs, functionOrigin, distributionMap(), withoutNulls(), allowedMethods(), buildDistributionConfig(), mergeConfig(), methodList() (+7 more)

### Community 95 - "routefunction.go"
Cohesion: 0.21
Nodes (14): methodRoute, routeEntry, Compare(), Supported(), TestCompareOrdersLikeICU(), weights(), escapeRegex(), localeCompare() (+6 more)

### Community 96 - "bundle.ts"
Cohesion: 0.19
Nodes (11): ADAPTERS, bundleFunction(), BundleRequest, BundleResult, describeBuildFailure(), DRIVER_FACTORIES, hashContents(), INCLUDED_DIR (+3 more)

### Community 98 - "policyfiles.go"
Cohesion: 0.28
Nodes (13): contained(), Plan(), resolved(), shown(), TestPlanMergesIdenticalFilesAndRejectsConflicts(), TestPlanRefusesAPlantedSymlinkOutOfTheDirectory(), TestPlanRefusesPathsOutsideTheDirectory(), TestWriteRefusesAFileSymlinkOutOfTheDirectory() (+5 more)

### Community 99 - "newHarness"
Cohesion: 0.19
Nodes (12): newHarness(), stateText(), TestPull(), TestPush(), TestPushFromAnUnsavedFileRemovesIt(), TestPushRefusesAStateOfAnotherProject(), TestShow(), TestUnlock() (+4 more)

### Community 100 - "functionEnv"
Cohesion: 0.14
Nodes (11): EnvUse, EnvVar, EnvFunction, EnvReport, EnvVariable, profile, LocaleCompare(), assertIDs() (+3 more)

### Community 101 - "Dump"
Cohesion: 0.26
Nodes (13): DumpResult, Dump(), FileName(), Redact(), toJSON(), withoutNulls(), newFake(), page() (+5 more)

### Community 102 - "edgeID"
Cohesion: 0.15
Nodes (14): Tag, edgeID(), trimHyphens(), allowedTagRune(), baseTags(), cleanLabel(), jsLower(), labelsFrom() (+6 more)

### Community 103 - "baseDeps"
Cohesion: 0.29
Nodes (13): TestGCSAdoptIsNilWhenMissingAndExplainsAForbiddenBucket(), TestGCSAdoptRecordsAnExistingBucket(), baseDeps(), gcsEntry(), options(), TestFunctionDeleteRemovesGrantsBeforeAccount(), TestGCSCreateExistingBucketNameIsExplained(), TestGCSCreateSendsPrivateBucketWithLabels() (+5 more)

### Community 104 - ".isValue"
Cohesion: 0.15
Nodes (6): behavior, jsonStringOf(), Bool, Null, Number, String

### Community 105 - ".message"
Cohesion: 0.28
Nodes (7): isJSSpace(), ParseRepeated(), tokenize(), unquote(), parser, token, tokenKind

### Community 108 - "names.go"
Cohesion: 0.29
Nodes (9): cacheID(), databaseID(), TestSanitizeAndFitName(), fitName(), sanitizeName(), truncateUTF16(), utf16Len(), functionPhysicalName() (+1 more)

### Community 109 - "localenv_test.go"
Cohesion: 0.38
Nodes (10): Apply(), declares(), read(), TestBOMIsKeptAndWindowsLineEndingsFollow(), TestCreatesTheFileWithRequiredSetAndOptionalCommented(), TestInvalidNamesAreSkippedAndADirectoryIsAnError(), TestKeepsExistingLinesAndAddsOnlyMissingNames(), TestRunningTwiceChangesNothingAndTheHeaderAppearsOnce() (+2 more)

### Community 110 - "newDNS"
Cohesion: 0.24
Nodes (9): Certificate, Dns, asciiOnly(), defaultZone(), isWithinZone(), newDNS(), normalizeCertDomain(), normalizeHostname() (+1 more)

### Community 111 - "fakeCDN"
Cohesion: 0.36
Nodes (5): fakeCDN, API, Invalidate(), NewClient(), TestInvalidateSendsOneBatchAndReturnsItsID()

### Community 112 - "saver"
Cohesion: 0.27
Nodes (6): assertNoUnsavedState(), findUnsavedStates(), saver(), shown(), uniqueUnsavedFile(), LocalStore

### Community 113 - "envfile.go"
Cohesion: 0.33
Nodes (8): closingQuote(), jsTrim(), Parse(), ParseOrdered(), TestParse(), TestParseErrorsNameTheLineAndNeverTheValue(), TestParseOrderedListsKeysInFirstSeenOrder(), unescape()

### Community 115 - "factory"
Cohesion: 0.28
Nodes (8): HTTP, newFunctionDriver(), NewHTTP(), Drivers(), DefaultHTTP(), factory(), TestFactoryBuildsEveryGCPDriverWithoutCredentials(), NewStorage()

### Community 117 - "JSOrder"
Cohesion: 0.25
Nodes (6): arrayIndex(), JSOrder(), jsOrder(), read(), SortKeys(), utf16Less()

### Community 118 - "resolveDatabases"
Cohesion: 0.39
Nodes (6): resolveDatabases(), databaseContext(), databaseSpec(), TestFunctionDatabaseAccessOpensTheDatabasePort(), TestFunctionDatabaseAccessResolvesOutputs(), TestFunctionDatabaseAccessToleratesExistingRulesAndNeedsAVPC()

### Community 119 - ".isValue"
Cohesion: 0.25
Nodes (3): Bool, Number, String

### Community 121 - "siteMetadata"
Cohesion: 0.38
Nodes (6): corsOf(), sameJSON(), siteMetadata(), websiteOf(), CorsRule, Settings

### Community 122 - "siteSpec"
Cohesion: 0.40
Nodes (6): liveConfig(), siteSpec(), TestAttachedOfKeepsASiteBucketOriginThatOtherPathsReach(), TestAttachedOfKeepsOnlyOriginsCloudgearDoesNotBuild(), TestIsSiteOriginTellsTheRestEndpointFromTheWebsiteOne(), apiCDN()

### Community 123 - "AssertSiteFiles"
Cohesion: 0.33
Nodes (6): cacheControlRules(), TestValidBuildCommand(), assertGlobs(), AssertSiteFiles(), ValidBuildCommand(), CacheRuleValue

### Community 125 - "NewReader"
Cohesion: 0.60
Nodes (5): NewReader(), setup(), TestReadBundleRejectsChangedContent(), TestReadBundleRejectsEscapingInclude(), TestReadBundleVerifiesHashAndKeepsIncludedFiles()

### Community 126 - "TableDecl"
Cohesion: 0.50
Nodes (3): Table, TableDecl, checkTableAttribute()

### Community 139 - "format"
Cohesion: 0.67
Nodes (4): format(), spec(), TestMissingFieldsAreNotEmptyValues(), TestSecretEnvChangesReadLikeTheTypeScript()

## Knowledge Gaps
- **1 isolated node(s):** `github.com/elaous/cloudgear/cli`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 551 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **40 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `credentials` connect `build` to `go_pkg_strings`, `context.Context`, `go_pkg_reflect`?**
  _High betweenness centrality (0.050) - this node is a cross-community bridge._
- **What connects `github.com/elaous/cloudgear/cli` to the rest of the system?**
  _1 weakly-connected nodes found - possible missing edges._
- **Should `go_pkg_strings` be split into smaller, more focused modules?**
  _Cohesion score 0.060235544968432975 - nodes in this community are weakly interconnected._
- **Why does `Analyzer` connect `Analyzer` to `Project`, `Model`, `Node`, `File`, `.readRoutes`, `analyze/analyze.go`?**
  _High betweenness centrality (0.027) - this node is a cross-community bridge._
- **Should `google.golang.org/protobuf/reflect/protoreflect.Message` be split into smaller, more focused modules?**
  _Cohesion score 0.018382649359026042 - nodes in this community are weakly interconnected._
- **Why does `Project` connect `Project` to `go_pkg_strings`, `Frontend`, `Node`, `testing.T`, `Analyzer`, `GenerateWith`?**
  _High betweenness centrality (0.027) - this node is a cross-community bridge._
- **Should `context.Context` be split into smaller, more focused modules?**
  _Cohesion score 0.044258064516129035 - nodes in this community are weakly interconnected._