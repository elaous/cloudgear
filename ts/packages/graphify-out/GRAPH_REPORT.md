# Graph Report - packages  (2026-12-07)

## Corpus Check
- 81 files · ~24,048 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 1021 nodes · 1919 edges · 55 communities (52 shown, 3 thin omitted)
- Extraction: 98% EXTRACTED · 2% INFERRED · 0% AMBIGUOUS · INFERRED: 30 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `6d05e2a3`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- dns/index.ts
- timed
- router.ts
- blob/package.json
- mail/index.ts
- events/index.ts
- functions/package.json
- blob/index.ts
- cdn/index.ts
- http.ts
- FunctionRouter
- aws.ts
- gcp-cdn.ts
- cache/index.ts
- cdn/package.json
- table/package.json
- mail/package.json
- secrets/index.ts
- dns/package.json
- events/package.json
- iam/index.ts
- CdnDriver
- cert-driver.ts
- blob/driver.ts
- BlobStore
- CertDriver
- cron.ts
- gcp.ts
- VercelResponse
- core/index.ts
- SsmSecretDriver
- SecretDriver
- SecretsManagerDriver
- BlobDriver
- database/index.ts
- MemorySecretDriver
- core/package.json
- MemoryBlobDriver
- network/index.ts
- CDN
- stream/index.ts
- createDynamoDbDriver
- vercel.ts
- instance/index.ts
- SecretRef
- registry/index.ts
- cache/package.json
- database/package.json
- debug/package.json
- iam/package.json
- instance/package.json
- network/package.json
- registry/package.json
- stream/package.json
- .constructor

## God Nodes (most connected - your core abstractions)
1. `timed()` - 32 edges
2. `FunctionRouter` - 27 edges
3. `debug()` - 22 edges
4. `VercelResponse` - 21 edges
5. `BlobStore` - 18 edges
6. `createHandler()` - 18 edges
7. `BlobDriver` - 16 edges
8. `SecretDriver` - 16 edges
9. `DnsRecordType` - 15 edges
10. `DnsDriver` - 14 edges

## Surprising Connections (you probably didn't know these)
- `GcsBlobDriver` --implements--> `BlobDriver`  [EXTRACTED]
  packages/blob/drivers/gcs.ts → packages/blob/driver.ts
- `MemoryBlobDriver` --implements--> `BlobDriver`  [EXTRACTED]
  packages/blob/drivers/memory.ts → packages/blob/driver.ts
- `S3BlobDriver` --implements--> `BlobDriver`  [EXTRACTED]
  packages/blob/drivers/s3.ts → packages/blob/driver.ts
- `BlobStore` --references--> `BlobDriver`  [EXTRACTED]
  packages/blob/index.ts → packages/blob/driver.ts
- `BlobStoreOptions` --references--> `BlobDriver`  [EXTRACTED]
  packages/blob/index.ts → packages/blob/driver.ts

## Import Cycles
- None detected.

## Communities (55 total, 3 thin omitted)

### Community 0 - "dns/index.ts"
Cohesion: 0.06
Nodes (43): DebugData, DebugSink, errorSummary(), isDebug(), redact(), BUILT_IN, createDnsDriver(), DEFAULT_TTL (+35 more)

### Community 1 - "timed"
Cohesion: 0.08
Nodes (32): timed(), createTableDriver(), factories, Item, KeyValue, QueryInput, QueryResult, registerTableDriver() (+24 more)

### Community 2 - "router.ts"
Cohesion: 0.06
Nodes (46): ALGORITHMS, Authenticator, INVALID_TOKEN, jwtAuth(), JwtAuthenticator, JwtAuthOptions, ScheduleSpec, EventInfo (+38 more)

### Community 3 - "blob/package.json"
Cohesion: 0.06
Nodes (29): createGcsDriver(), GcsBlobDriver, GcsClient, isNotFound(), createS3Driver(), isNotFound(), S3BlobDriver, withAccessHint() (+21 more)

### Community 4 - "mail/index.ts"
Cohesion: 0.09
Nodes (24): createMailDriver(), factories, MailDriver, MailDriverFactory, MailDriverOptions, MailMessage, MailProvider, registerMailDriver() (+16 more)

### Community 5 - "events/index.ts"
Cohesion: 0.09
Nodes (23): assertBusName(), assertEventSource(), assertEventType(), createEventDriver(), EventDriver, EventDriverFactory, EventDriverOptions, EventProvider (+15 more)

### Community 6 - "functions/package.json"
Cohesion: 0.09
Nodes (24): dependencies, @aws-crypto/sha256-js@^5.2.0, @aws-sdk/credential-provider-node@^3.972.88, @cloudgear/debug@workspace:*, jose@^6.2.13, @smithy/protocol-http@^5.6.2, @smithy/signature-v4@^5.7.4, exports (+16 more)

### Community 7 - "blob/index.ts"
Cohesion: 0.12
Nodes (26): assertBuildCommand(), assertCorsRules(), assertGlobs(), assertSiteFiles(), assertStrings(), assertWebSiteDocuments(), BLOB_OPERATIONS, BlobClients (+18 more)

### Community 8 - "cdn/index.ts"
Cohesion: 0.11
Nodes (23): ProviderOptions, BUILT_IN, CdnDriverFactory, CdnProvider, CdnState, factories, registerCdnDriver(), assertProvider() (+15 more)

### Community 9 - "http.ts"
Cohesion: 0.11
Nodes (23): ANY_METHOD, assertRouteMethod(), buildInput(), CloudgearResponse, compilePath(), escapeRegex(), Handler, HOP_BY_HOP (+15 more)

### Community 10 - "FunctionRouter"
Cohesion: 0.18
Nodes (4): debug(), assertMethod(), addCdnDigest(), FunctionRouter

### Community 11 - "aws.ts"
Cohesion: 0.16
Nodes (24): BusEvent, createHandler(), prepare(), runAsync(), FunctionUrlResult, isBusEvent(), isOriginalRequest(), isScheduled() (+16 more)

### Community 12 - "gcp-cdn.ts"
Cohesion: 0.13
Nodes (14): createGcpCdnDriver(), createGcpCertDriver(), defaultAuth(), GcpCdnDriver, GcpCertDriver, getOrNull(), projectOf(), Requester (+6 more)

### Community 13 - "cache/index.ts"
Cohesion: 0.12
Nodes (14): assertCacheName(), Cache, CACHE_ENGINES, CACHE_PROVIDERS, CACHE_SIZES, CacheEngine, CacheOptions, CacheProvider (+6 more)

### Community 14 - "cdn/package.json"
Cohesion: 0.12
Nodes (20): dependencies, @aws-sdk/client-acm@^3.700.0, @aws-sdk/client-cloudfront@^3.700.0, @cloudgear/blob@workspace:*, @cloudgear/debug@workspace:*, @cloudgear/dns@workspace:*, exports, ./gcp-names (+12 more)

### Community 15 - "table/package.json"
Cohesion: 0.11
Nodes (20): @aws-sdk/client-dynamodb, @aws-sdk/lib-dynamodb, optional, optional, dependencies, @cloudgear/debug@workspace:*, exports, ./drivers/dynamodb (+12 more)

### Community 16 - "mail/package.json"
Cohesion: 0.12
Nodes (18): optional, dependencies, @cloudgear/debug@workspace:*, @cloudgear/dns@workspace:*, exports, ./drivers/memory, ./drivers/ses, @cloudgear/debug (+10 more)

### Community 17 - "secrets/index.ts"
Cohesion: 0.19
Nodes (16): BUILT_IN, createSecretDriver(), DEFAULT_SERVICE, factories, registerSecretDriver(), SecretDriverFactory, EnvBinding, hydrate() (+8 more)

### Community 18 - "dns/package.json"
Cohesion: 0.12
Nodes (17): optional, dependencies, @cloudgear/debug@workspace:*, exports, ./drivers/gandi, ./drivers/memory, ./drivers/route53, @cloudgear/debug (+9 more)

### Community 19 - "events/package.json"
Cohesion: 0.13
Nodes (16): optional, dependencies, @cloudgear/debug@workspace:*, exports, ./drivers/eventbridge, ./drivers/memory, @cloudgear/debug, name (+8 more)

### Community 20 - "iam/index.ts"
Cohesion: 0.15
Nodes (11): assertPolicyDocument(), assertPolicyName(), broadStatements(), hasBucketWildcard(), MAX_POLICY_CHARS, Policy, PolicyDocument, PolicyOptions (+3 more)

### Community 21 - "CdnDriver"
Cohesion: 0.19
Nodes (8): CdnDriver, CdnInfo, createCdnDriver(), CloudFrontCdnDriver, createCloudFrontDriver(), createMemoryCdnDriver(), MemoryCdnDriver, sites

### Community 22 - "cert-driver.ts"
Cohesion: 0.15
Nodes (12): BUILT_IN, CertDriverFactory, CertDriverOptions, CertState, factories, registerCertDriver(), ACM_REGION, AcmCertDriver (+4 more)

### Community 23 - "blob/driver.ts"
Cohesion: 0.15
Nodes (13): assertS3BucketName(), BlobDriverFactory, BlobDriverOptions, BlobProvider, BUILT_IN, builtInBlobDriver(), createBlobDriver(), factories (+5 more)

### Community 25 - "CertDriver"
Cohesion: 0.21
Nodes (7): CertDriver, CertInfo, createCertDriver(), certs, createMemoryCertDriver(), MemoryCertDriver, Cert

### Community 26 - "cron.ts"
Cohesion: 0.20
Nodes (14): cron(), CronSchedule, DAYS, expandDaysOfWeek(), FIELDS, FieldSpec, fieldValue(), MONTHS (+6 more)

### Community 27 - "gcp.ts"
Cohesion: 0.20
Nodes (11): FunctionUrlEvent, HandlerOptions, bodyText(), createHandler(), GcpRequest, GcpResponse, isUtf8(), toFunctionUrlEvent() (+3 more)

### Community 29 - "core/index.ts"
Cohesion: 0.15
Nodes (9): BlobAccess, grant(), permissions, policy(), PolicyOptions, allOf(), Check, guard() (+1 more)

### Community 30 - "SsmSecretDriver"
Cohesion: 0.22
Nodes (4): SecretDriverOptions, Client, createSsmDriver(), SsmSecretDriver

### Community 31 - "SecretDriver"
Cohesion: 0.18
Nodes (6): SecretDriver, SecretProvider, SecretService, SecretBindingSpec, SecretStore, SecretStoreOptions

### Community 32 - "SecretsManagerDriver"
Cohesion: 0.27
Nodes (4): Client, createSecretsManagerDriver(), notFound(), SecretsManagerDriver

### Community 33 - "BlobDriver"
Cohesion: 0.29
Nodes (3): BlobDriver, withDebug(), run()

### Community 34 - "database/index.ts"
Cohesion: 0.20
Nodes (10): assertDatabaseName(), assertRegionId(), Database, DATABASE_PROVIDERS, DATABASE_SIZES, DatabaseOptions, DatabaseProvider, DatabaseSize (+2 more)

### Community 35 - "MemorySecretDriver"
Cohesion: 0.21
Nodes (4): createMemorySecretDriver(), isDirectChild(), MemorySecretDriver, stores

### Community 36 - "core/package.json"
Cohesion: 0.22
Nodes (10): dependencies, @cloudgear/blob@workspace:*, @cloudgear/functions@workspace:*, exports, @cloudgear/blob, name, private, type (+2 more)

### Community 37 - "MemoryBlobDriver"
Cohesion: 0.22
Nodes (3): createMemoryDriver(), MemoryBlobDriver, stores

### Community 38 - "network/index.ts"
Cohesion: 0.24
Nodes (7): assertIds(), MAX_SECURITY_GROUPS, MAX_SUBNETS, Network, NetworkOptions, NetworkProvider, NETWORK_FIELDS

### Community 39 - "CDN"
Cohesion: 0.33
Nodes (3): CDN, objectPath(), trimTrailingSlashes()

### Community 40 - "stream/index.ts"
Cohesion: 0.25
Nodes (7): assertStreamName(), DEFAULT_RETENTION_HOURS, DEFAULT_SHARDS, Stream, StreamMode, StreamOptions, StreamProvider

### Community 41 - "createDynamoDbDriver"
Cohesion: 0.42
Nodes (4): createDynamoDbDriver(), keyFromItem(), keyOf(), SendClient

### Community 42 - "vercel.ts"
Cohesion: 0.29
Nodes (4): parseCookies(), VercelRequest, VercelRequestInit, VercelRequestQuery

### Community 43 - "instance/index.ts"
Cohesion: 0.25
Nodes (6): Instance, INSTANCE_SIZES, InstanceOptions, InstanceProvider, InstanceSize, MAX_USER_DATA_BYTES

### Community 44 - "SecretRef"
Cohesion: 0.29
Nodes (4): assertEnvName(), assertSecretName(), parseSecretPath(), SecretRef

### Community 45 - "registry/index.ts"
Cohesion: 0.33
Nodes (5): assertRepositoryName(), DEFAULT_KEEP_UNTAGGED_DAYS, Registry, RegistryOptions, RegistryProvider

### Community 46 - "cache/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 47 - "database/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 48 - "debug/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 49 - "iam/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 50 - "instance/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 51 - "network/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 52 - "registry/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

### Community 53 - "stream/package.json"
Cohesion: 0.33
Nodes (5): exports, name, private, type, version

## Knowledge Gaps
- **3 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `timed()` connect `timed` to `dns/index.ts`, `BlobDriver`, `router.ts`, `mail/index.ts`, `events/index.ts`, `CDN`, `cdn/index.ts`, `blob/index.ts`, `FunctionRouter`, `aws.ts`, `SecretRef`, `secrets/index.ts`, `CertDriver`?**
  _High betweenness centrality (0.280) - this node is a cross-community bridge._
- **Should `dns/index.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.05864197530864197 - nodes in this community are weakly interconnected._
- **Why does `debug()` connect `FunctionRouter` to `dns/index.ts`, `timed`, `router.ts`, `CDN`, `cdn/index.ts`, `blob/index.ts`, `aws.ts`, `secrets/index.ts`, `BlobStore`?**
  _High betweenness centrality (0.090) - this node is a cross-community bridge._
- **Should `timed` be split into smaller, more focused modules?**
  _Cohesion score 0.07759562841530054 - nodes in this community are weakly interconnected._
- **Why does `BlobDriver` connect `BlobDriver` to `blob/package.json`, `MemoryBlobDriver`, `blob/index.ts`, `blob/driver.ts`, `BlobStore`?**
  _High betweenness centrality (0.084) - this node is a cross-community bridge._
- **Should `router.ts` be split into smaller, more focused modules?**
  _Cohesion score 0.06386066763425254 - nodes in this community are weakly interconnected._
- **Should `blob/package.json` be split into smaller, more focused modules?**
  _Cohesion score 0.05893719806763285 - nodes in this community are weakly interconnected._