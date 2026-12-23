# Graph Report - packages  (2026-12-23)

## Corpus Check
- 97 files · ~27,066 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 1136 nodes · 2159 edges · 66 communities (60 shown, 6 thin omitted)
- Extraction: 99% EXTRACTED · 1% INFERRED · 0% AMBIGUOUS · INFERRED: 31 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `248a2612`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- dns/driver.ts
- timed
- functions/index.ts
- router.ts
- mail/index.ts
- events/index.ts
- FunctionRouter
- blob/index.ts
- blob/package.json
- route53.ts
- functions/package.json
- cdn/index.ts
- http.ts
- cache/index.ts
- VercelResponse
- BlobStore
- CdnDriver
- secrets/index.ts
- cdn/package.json
- cert-driver.ts
- iam/index.ts
- http.ts
- table/package.json
- dns/package.json
- gcp-cdn.ts
- drivers/vercel.ts
- blob/driver.ts
- mail/package.json
- events/package.json
- core/index.ts
- cron.ts
- SsmSecretDriver
- BlobDriver
- debug/index.ts
- DnsDriver
- secretsmanager.ts
- database/index.ts
- DnsRecordType
- network/index.ts
- gcp.ts
- secrets/drivers/memory.ts
- S3BlobDriver
- acm.ts
- core/package.json
- MemoryBlobDriver
- client.ts
- SecretDriver
- stream/index.ts
- DnsRecord
- functions/vercel.ts
- instance/index.ts
- registry/index.ts
- cache/package.json
- database/package.json
- debug/package.json
- vercel.browser.ts
- iam/package.json
- instance/package.json
- network/package.json
- registry/package.json
- secrets/builtin.ts
- SecretRef
- stream/package.json
- sign.browser.ts
- endpoints.ts

## God Nodes (most connected - your core abstractions)
1. `timed()` - 32 edges
2. `FunctionRouter` - 29 edges
3. `debug()` - 26 edges
4. `VercelResponse` - 21 edges
5. `createHandler()` - 20 edges
6. `BlobDriver` - 18 edges
7. `BlobStore` - 18 edges
8. `DnsRecordType` - 18 edges
9. `DnsDriver` - 18 edges
10. `SecretDriver` - 18 edges

## Surprising Connections (you probably didn't know these)
- `run()` --calls--> `timed()`  [EXTRACTED]
  blob/index.ts → debug/index.ts
- `CdnOptions` --references--> `BlobStore`  [EXTRACTED]
  cdn/index.ts → blob/index.ts
- `servesRouter()` --calls--> `normalizeHostname()`  [EXTRACTED]
  cdn/endpoints.ts → dns/driver.ts
- `guard()` --calls--> `response()`  [EXTRACTED]
  core/index.ts → functions/http.ts
- `createHandler()` --calls--> `debug()`  [EXTRACTED]
  functions/drivers/aws.ts → debug/index.ts

## Import Cycles
- 2-file cycle: `functions/node.ts -> functions/router.ts -> functions/node.ts`

## Communities (66 total, 6 thin omitted)

### Community 0 - "dns/driver.ts"
Cohesion: 0.14
Nodes (22): assertProvider(), BUILT_IN, BUILT_IN, memoryDriver(), createDnsDriver(), DnsDriverFactory, DnsDriverOptions, DnsProvider (+14 more)

### Community 1 - "timed"
Cohesion: 0.07
Nodes (38): timed(), @aws-sdk/client-dynamodb, @aws-sdk/lib-dynamodb, createTableDriver(), factories, Item, KeyValue, QueryInput (+30 more)

### Community 2 - "functions/index.ts"
Cohesion: 0.11
Nodes (25): ALGORITHMS, Authenticator, INVALID_TOKEN, jwtAuth(), JwtAuthenticator, JwtAuthOptions, ScheduleSpec, Principal (+17 more)

### Community 3 - "router.ts"
Cohesion: 0.07
Nodes (24): assertTimeoutMs(), Provider, findUp(), PROJECT_MARKERS, readEndpoints(), scriptPath(), THIS_FILE, Authentication (+16 more)

### Community 4 - "mail/index.ts"
Cohesion: 0.09
Nodes (24): createMailDriver(), factories, MailDriver, MailDriverFactory, MailDriverOptions, MailMessage, MailProvider, registerMailDriver() (+16 more)

### Community 5 - "events/index.ts"
Cohesion: 0.09
Nodes (23): assertBusName(), assertEventSource(), assertEventType(), createEventDriver(), EventDriver, EventDriverFactory, EventDriverOptions, EventProvider (+15 more)

### Community 6 - "FunctionRouter"
Cohesion: 0.16
Nodes (6): fetchWithHeaderTimeout(), assertMethod(), addCdnDigest(), FunctionRouter, request(), sha256Hex()

### Community 7 - "blob/index.ts"
Cohesion: 0.12
Nodes (26): assertBuildCommand(), assertCorsRules(), assertGlobs(), assertSiteFiles(), assertStrings(), assertWebSiteDocuments(), BLOB_OPERATIONS, BlobClients (+18 more)

### Community 8 - "blob/package.json"
Cohesion: 0.07
Nodes (28): createGcsDriver(), GcsBlobDriver, GcsClient, isNotFound(), optional, browser, ./builtin, ./builtin.ts (+20 more)

### Community 9 - "route53.ts"
Cohesion: 0.26
Nodes (7): quoteTxt(), withTrailingDot(), format(), createRoute53Driver(), format(), Route53DnsDriver, SendClient

### Community 10 - "functions/package.json"
Cohesion: 0.07
Nodes (31): browser, ./node, ./node.ts, ./sign, ./sign.ts, ./vercel, ./vercel.ts, dependencies (+23 more)

### Community 11 - "cdn/index.ts"
Cohesion: 0.12
Nodes (19): ProviderOptions, BUILT_IN, CdnDriverFactory, CdnProvider, CdnState, factories, registerCdnDriver(), CdnOptions (+11 more)

### Community 12 - "http.ts"
Cohesion: 0.10
Nodes (32): errorSummary(), BusEvent, createHandler(), prepare(), runAsync(), FunctionUrlResult, isBusEvent(), isOriginalRequest() (+24 more)

### Community 13 - "cache/index.ts"
Cohesion: 0.13
Nodes (14): assertCacheName(), Cache, CACHE_ENGINES, CACHE_PROVIDERS, CACHE_SIZES, CacheEngine, CacheOptions, CacheProvider (+6 more)

### Community 16 - "CdnDriver"
Cohesion: 0.13
Nodes (11): CdnDriver, CdnInfo, createCdnDriver(), CloudFrontCdnDriver, createCloudFrontDriver(), createMemoryCdnDriver(), MemoryCdnDriver, sites (+3 more)

### Community 17 - "secrets/index.ts"
Cohesion: 0.15
Nodes (21): isBrowser(), memoryDriver(), createSecretDriver(), DEFAULT_SERVICE, factories, parseSecretPath(), registerSecretDriver(), SecretProvider (+13 more)

### Community 18 - "cdn/package.json"
Cohesion: 0.07
Nodes (31): browser, ./cdn-driver, ./cdn-driver.ts, ./cert-driver, ./cert-driver.ts, ./endpoints, ./endpoints.ts, dependencies (+23 more)

### Community 19 - "cert-driver.ts"
Cohesion: 0.12
Nodes (13): BUILT_IN, CertDriver, CertDriverFactory, CertInfo, CertProvider, createCertDriver(), factories, registerCertDriver() (+5 more)

### Community 20 - "iam/index.ts"
Cohesion: 0.15
Nodes (11): assertPolicyDocument(), assertPolicyName(), broadStatements(), hasBucketWildcard(), MAX_POLICY_CHARS, Policy, PolicyDocument, PolicyOptions (+3 more)

### Community 21 - "http.ts"
Cohesion: 0.12
Nodes (23): HandlerOptions, assertRouteMethod(), CloudgearResponse, compilePath(), escapeRegex(), Handler, HOP_BY_HOP, invoke() (+15 more)

### Community 22 - "table/package.json"
Cohesion: 0.11
Nodes (18): createDynamoDbDriver(), keyFromItem(), keyOf(), optional, optional, dependencies, @cloudgear/debug@workspace:*, exports (+10 more)

### Community 23 - "dns/package.json"
Cohesion: 0.10
Nodes (21): optional, browser, ./builtin, ./builtin.ts, dependencies, @cloudgear/debug@workspace:*, exports, ./drivers/gandi (+13 more)

### Community 24 - "gcp-cdn.ts"
Cohesion: 0.16
Nodes (11): createGcpCdnDriver(), createGcpCertDriver(), defaultAuth(), GcpCdnDriver, GcpCertDriver, getOrNull(), projectOf(), Requester (+3 more)

### Community 25 - "drivers/vercel.ts"
Cohesion: 0.19
Nodes (12): apexName(), createVercelDriver(), distinct(), format(), readBounded(), recordName(), refuseSegments(), unquoteTxt() (+4 more)

### Community 26 - "blob/driver.ts"
Cohesion: 0.16
Nodes (15): BUILT_IN, BUILT_IN, memoryDriver(), assertS3BucketName(), BlobData, BlobDriverFactory, BlobDriverOptions, BlobProvider (+7 more)

### Community 27 - "mail/package.json"
Cohesion: 0.12
Nodes (18): optional, dependencies, @cloudgear/debug@workspace:*, @cloudgear/dns@workspace:*, exports, ./drivers/memory, ./drivers/ses, @cloudgear/debug (+10 more)

### Community 28 - "events/package.json"
Cohesion: 0.13
Nodes (16): optional, dependencies, @cloudgear/debug@workspace:*, exports, ./drivers/eventbridge, ./drivers/memory, @cloudgear/debug, name (+8 more)

### Community 29 - "core/index.ts"
Cohesion: 0.14
Nodes (9): BlobAccess, grant(), permissions, policy(), PolicyOptions, allOf(), Check, guard() (+1 more)

### Community 30 - "cron.ts"
Cohesion: 0.20
Nodes (14): cron(), CronSchedule, DAYS, expandDaysOfWeek(), FIELDS, FieldSpec, fieldValue(), MONTHS (+6 more)

### Community 31 - "SsmSecretDriver"
Cohesion: 0.22
Nodes (4): SecretDriverOptions, Client, createSsmDriver(), SsmSecretDriver

### Community 32 - "BlobDriver"
Cohesion: 0.27
Nodes (3): BlobDriver, withDebug(), run()

### Community 33 - "debug/index.ts"
Cohesion: 0.19
Nodes (8): debug(), DebugData, DebugSink, DEFAULT_FETCH_TIMEOUT_MS, isDebug(), redact(), allowHeader(), boundedRequest()

### Community 34 - "DnsDriver"
Cohesion: 0.18
Nodes (5): DnsDriver, createMemoryDriver(), MemoryDnsDriver, zones, DnsOptions

### Community 35 - "secretsmanager.ts"
Cohesion: 0.27
Nodes (4): Client, createSecretsManagerDriver(), notFound(), SecretsManagerDriver

### Community 36 - "database/index.ts"
Cohesion: 0.20
Nodes (10): assertDatabaseName(), assertRegionId(), Database, DATABASE_PROVIDERS, DATABASE_SIZES, DatabaseOptions, DatabaseProvider, DatabaseSize (+2 more)

### Community 37 - "DnsRecordType"
Cohesion: 0.29
Nodes (5): DEFAULT_TTL, DnsRecordType, createGandiDriver(), GandiDnsDriver, GandiOptions

### Community 38 - "network/index.ts"
Cohesion: 0.24
Nodes (7): assertIds(), MAX_SECURITY_GROUPS, MAX_SUBNETS, Network, NetworkOptions, NetworkProvider, NETWORK_FIELDS

### Community 39 - "gcp.ts"
Cohesion: 0.27
Nodes (8): FunctionUrlEvent, bodyText(), createHandler(), GcpRequest, GcpResponse, isUtf8(), toFunctionUrlEvent(), writable()

### Community 40 - "secrets/drivers/memory.ts"
Cohesion: 0.21
Nodes (4): createMemorySecretDriver(), isDirectChild(), MemorySecretDriver, stores

### Community 41 - "S3BlobDriver"
Cohesion: 0.27
Nodes (4): createS3Driver(), isNotFound(), S3BlobDriver, withAccessHint()

### Community 42 - "acm.ts"
Cohesion: 0.20
Nodes (8): CertDriverOptions, CertState, ACM_REGION, AcmCertDriver, ALL_STATUSES, createAcmDriver(), RANK, STATES

### Community 43 - "core/package.json"
Cohesion: 0.22
Nodes (10): dependencies, @cloudgear/blob@workspace:*, @cloudgear/functions@workspace:*, exports, @cloudgear/blob, name, private, type (+2 more)

### Community 44 - "MemoryBlobDriver"
Cohesion: 0.22
Nodes (3): createMemoryDriver(), MemoryBlobDriver, stores

### Community 45 - "client.ts"
Cohesion: 0.27
Nodes (7): bodyBytes(), CdnClient, cdnClient(), CdnClientOptions, pageOrigin(), sha256Hex(), WRITES

### Community 47 - "stream/index.ts"
Cohesion: 0.25
Nodes (7): assertStreamName(), DEFAULT_RETENTION_HOURS, DEFAULT_SHARDS, Stream, StreamMode, StreamOptions, StreamProvider

### Community 49 - "functions/vercel.ts"
Cohesion: 0.29
Nodes (4): parseCookies(), VercelRequest, VercelRequestInit, VercelRequestQuery

### Community 50 - "instance/index.ts"
Cohesion: 0.25
Nodes (6): Instance, INSTANCE_SIZES, InstanceOptions, InstanceProvider, InstanceSize, MAX_USER_DATA_BYTES

### Community 51 - "registry/index.ts"
Cohesion: 0.33
Nodes (5): assertRepositoryName(), DEFAULT_KEEP_UNTAGGED_DAYS, Registry, RegistryOptions, RegistryProvider

### Community 52 - "cache/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 53 - "database/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 54 - "debug/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 55 - "vercel.browser.ts"
Cohesion: 0.33
Nodes (4): VercelRequest, VercelRequestInit, VercelRequestQuery, VercelResponse

### Community 56 - "iam/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 57 - "instance/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 58 - "network/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 59 - "registry/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 60 - "secrets/builtin.ts"
Cohesion: 0.33
Nodes (3): BUILT_IN, BUILT_IN, SecretDriverFactory

### Community 61 - "SecretRef"
Cohesion: 0.40
Nodes (3): assertEnvName(), assertSecretName(), SecretRef

### Community 62 - "stream/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 64 - "endpoints.ts"
Cohesion: 0.83
Nodes (3): findUp(), readDeployedCdn(), servesRouter()

## Knowledge Gaps
- **6 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `timed()` connect `timed` to `BlobDriver`, `debug/index.ts`, `dns/driver.ts`, `router.ts`, `mail/index.ts`, `events/index.ts`, `FunctionRouter`, `blob/index.ts`, `route53.ts`, `cdn/index.ts`, `http.ts`, `SecretDriver`, `CdnDriver`, `DnsRecord`, `secrets/index.ts`, `cert-driver.ts`?**
  _High betweenness centrality (0.237) - this node is a cross-community bridge._
- **Should `dns/driver.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.13548387096774195 - nodes in this community are weakly interconnected._
- **Why does `debug()` connect `debug/index.ts` to `timed`, `router.ts`, `DnsRecordType`, `FunctionRouter`, `blob/index.ts`, `cdn/index.ts`, `http.ts`, `BlobStore`, `CdnDriver`, `secrets/index.ts`, `drivers/vercel.ts`?**
  _High betweenness centrality (0.087) - this node is a cross-community bridge._
- **Should `timed` be split into smaller, more focused modules?**
  _Cohesion score 0.0673903211216644 - nodes in this community are weakly interconnected._
- **Why does `BlobDriver` connect `BlobDriver` to `blob/index.ts`, `blob/package.json`, `S3BlobDriver`, `MemoryBlobDriver`, `BlobStore`, `blob/driver.ts`?**
  _High betweenness centrality (0.049) - this node is a cross-community bridge._
- **Should `functions/index.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.10591133004926108 - nodes in this community are weakly interconnected._
- **Should `router.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.0746031746031746 - nodes in this community are weakly interconnected._