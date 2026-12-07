# Graph Report - python  (2026-12-07)

## Corpus Check
- 57 files · ~30,404 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 1108 nodes · 2656 edges · 53 communities (40 shown, 13 thin omitted)
- Extraction: 87% EXTRACTED · 13% INFERRED · 0% AMBIGUOUS · INFERRED: 349 edges (avg confidence: 0.91)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `6d05e2a3`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- TableKey
- dns.py
- test_conformance_declarations.py
- test_functions.py
- fetch.py
- test_blob.py
- events.py
- Router
- debug.py
- functions.py
- remote.py
- core.py
- test_secrets.py
- test_functions_fetch.py
- Request
- Any
- test_cdn.py
- pytest
- BlobStore
- mail.py
- test_mail.py
- test_functions_remote.py
- re
- jwt_auth
- load_endpoints
- FakeManager
- cdn.py
- CertInfo
- cloudgear/__init__.py
- SecretDriver
- Any
- S3BlobDriver
- SecretsManagerDriver
- SecretStore
- Mailer
- blob.py
- GcsBlobDriver
- SsmSecretDriver
- CdnInfo
- test_gcp_drivers
- MemoryBlobDriver
- test_conformance_dns.py
- json
- BlobDriver
- .__init__
- Server
- _Path
- test_conformance_blob.py
- register_mail_driver
- _Threading
- test_remote_call_times_out
- cloudgear

## God Nodes (most connected - your core abstractions)
1. `Router` - 50 edges
2. `router()` - 30 edges
3. `BlobStore` - 27 edges
4. `TableKey` - 24 edges
5. `Request` - 23 edges
6. `Context` - 22 edges
7. `DNS` - 18 edges
8. `fetch_path()` - 18 edges
9. `Table` - 17 edges
10. `run()` - 17 edges

## Surprising Connections (you probably didn't know these)
- `core` --references--> `jwt_auth()`  [INFERRED]
  python/README.md → python/src/cloudgear/auth.py
- `functions` --references--> `jwt_auth()`  [INFERRED]
  python/README.md → python/src/cloudgear/auth.py
- `driver registries` --references--> `register_blob_driver()`  [INFERRED]
  python/README.md → python/src/cloudgear/blob.py
- `Table` --references--> `memory_mail()`  [INFERRED]
  python/README.md → python/src/cloudgear/drivers/memory_mail.py
- `Cache` --references--> `MemorySecretDriver`  [INFERRED]
  python/README.md → python/src/cloudgear/drivers/memory_secrets.py

## Import Cycles
- 2-file cycle: `python/src/cloudgear/fetch.py -> python/src/cloudgear/functions.py -> python/src/cloudgear/fetch.py`

## Communities (53 total, 13 thin omitted)

### Community 0 - "TableKey"
Cohesion: 0.05
Nodes (35): DynamoDbTableDriver, _from_dynamo(), _to_dynamo(), MemoryTableDriver, _order(), reset_memory_tables(), _strip(), _check_attribute() (+27 more)

### Community 1 - "dns.py"
Cohesion: 0.05
Nodes (37): dns, _serves_router(), _clean(), create_dns_driver(), create_memory_driver(), _default_zone(), DNS, DnsDriver (+29 more)

### Community 2 - "test_conformance_declarations.py"
Cohesion: 0.06
Nodes (51): instance, network, registry, stream, database, iam, assert_database_name(), assert_region_id(), Database, assert_policy_document(), assert_policy_name(), broad_statements(), _filled() (+43 more)

### Community 3 - "test_functions.py"
Cohesion: 0.07
Nodes (49): Error, RateLimit, Response, call(), echo(), FakeHeaders, FakeRequest, gcp_router() (+41 more)

### Community 4 - "fetch.py"
Cohesion: 0.10
Nodes (29): functions, _add_cdn_digest(), _check_method(), close(), _encode_body(), encode_uri_component(), fetch_path(), fetch_route() (+21 more)

### Community 5 - "test_blob.py"
Cohesion: 0.06
Nodes (18): Cache, reset_memory_blobs(), Denied, FakeBlob, FakeBucket, FakeGcs, FakeS3, memory() (+10 more)

### Community 6 - "events.py"
Cohesion: 0.08
Nodes (17): cloudgear (Python), driver registries, Table, EventBridgeDriver, memory_events(), MemoryEventDriver, reset_memory_events(), check_bus_name() (+9 more)

### Community 7 - "Router"
Cohesion: 0.09
Nodes (10): Serving, Context, _reason(), _remote_call(), _Route, Router, _synthetic_request(), test_default_credentials_are_resolved_once() (+2 more)

### Community 8 - "debug.py"
Cohesion: 0.08
Nodes (16): debug, debug(), error_summary(), _fields(), is_debug(), redact(), set_debug_sink(), _utf16() (+8 more)

### Community 9 - "functions.py"
Cohesion: 0.12
Nodes (23): _cron_value(), _dumps(), _error(), EventInfo, _gcp_headers(), _gcp_response(), _gcp_target(), _invoke() (+15 more)

### Community 10 - "remote.py"
Cohesion: 0.11
Nodes (11): _gcp_event(), _auth_mode(), call_function(), _NoRedirect, _post(), region_from_url(), serialize_request(), _sign() (+3 more)

### Community 11 - "core.py"
Cohesion: 0.15
Nodes (17): core, all_of(), any_of(), authenticated(), claim(), check(), guard(), decorate() (+9 more)

### Community 12 - "test_secrets.py"
Cohesion: 0.15
Nodes (13): _direct_child(), MemorySecretDriver, reset_memory_secrets(), SecretBinding, secrets_loader(), memory(), test_get_reads_the_environment_then_the_store(), test_loader_fills_env_without_overwriting() (+5 more)

### Community 13 - "test_functions_fetch.py"
Cohesion: 0.10
Nodes (10): respond_bytes(), listening(), test_ambiguous_path_needs_a_method(), test_binary_responses_and_prepare(), test_fetch_errors(), test_fetch_path_to_function_url_uses_invoke_protocol(), test_fetch_via_cdn_sets_payload_digest(), test_listen_twice_fails() (+2 more)

### Community 14 - "Request"
Cohesion: 0.12
Nodes (6): JwtAuthenticator, _js_strip(), _Limiter, parse_cookies(), Request, test_request()

### Community 15 - "Any"
Cohesion: 0.11
Nodes (8): build_input(), _loads(), parse_body(), parse_query(), _plain_input(), _reject_constant(), _unescape(), test_input()

### Community 16 - "test_cdn.py"
Cohesion: 0.17
Nodes (11): CDN, _object_path(), urljoin_origin(), cert(), test_fetch_bucket_object(), test_fetch_option_and_router_checks(), test_fetch_through_router(), test_object_path() (+3 more)

### Community 17 - "pytest"
Cohesion: 0.15
Nodes (10): test_policy_document_limit_counts_compact_json(), test_policy_size_counts_whole_floats_without_a_point(), FakeEvents, test_bus_declaration_is_checked(), test_cache_declaration_is_checked(), test_cache_location(), test_detail_must_be_strict_json(), test_eventbridge_request() (+2 more)

### Community 18 - "BlobStore"
Cohesion: 0.21
Nodes (3): BlobStore, test_blob_registry_receives_location_and_region(), test_blob_unknown_provider_error_mentions_register()

### Community 19 - "mail.py"
Cohesion: 0.19
Nodes (5): MemoryMailDriver, _content(), SesMailDriver, MailDriver, Message

### Community 20 - "test_mail.py"
Cohesion: 0.19
Nodes (12): memory_mail(), reset_memory_mail(), FakeSes, mailer(), memory(), test_declaration_is_checked(), test_messages_are_checked(), test_named_addresses_and_subdomain_senders() (+4 more)

### Community 21 - "test_functions_remote.py"
Cohesion: 0.17
Nodes (8): function_handler(), remote_router(), test_jwt_auth_needs_issuer(), test_mode_follows_endpoints(), test_remote_call_signs_and_forwards(), test_remote_failures(), test_remote_forwards_principal_token_and_original_request(), __call__()

### Community 22 - "re"
Cohesion: 0.24
Nodes (10): check_env_name(), check_secret_name(), parse_secret_path(), _valid_segment(), run(), test_env_name(), test_object_path(), test_parse_path() (+2 more)

### Community 23 - "jwt_auth"
Cohesion: 0.29
Nodes (12): jwt_auth(), jwks_handler(), make_key(), request(), test_jwt_auth_accepts_and_rejects(), test_jwt_auth_custom_header_ignores_iat_and_refreshes_keys(), test_jwt_auth_rejects_shared_secret_algorithm(), test_jwt_auth_unreachable_jwks_raises() (+4 more)

### Community 24 - "load_endpoints"
Cohesion: 0.18
Nodes (9): Api, Endpoints, _find_up(), load_endpoints(), _RemoteConfig, test_api_domain_and_cdn_kinds(), build(), test_endpoints_routes_must_be_an_object() (+1 more)

### Community 25 - "FakeManager"
Cohesion: 0.14
Nodes (3): FakeManager, FakeSsm, Missing

### Community 26 - "cdn.py"
Cohesion: 0.21
Nodes (9): cdn, CdnDriver, CertDriver, create_cdn_driver(), create_cert_driver(), register_cdn_driver(), register_cert_driver(), reset_memory() (+1 more)

### Community 27 - "CertInfo"
Cohesion: 0.19
Nodes (7): AcmCertDriver, _boto(), CertInfo, MemoryCertDriver, FakeAcm, test_acm(), test_status_url_through_memory()

### Community 29 - "SecretDriver"
Cohesion: 0.15
Nodes (4): _create_driver(), _hydrate(), SecretDriver, load()

### Community 31 - "S3BlobDriver"
Cohesion: 0.26
Nodes (3): _code(), S3BlobDriver, _with_access_hint()

### Community 32 - "SecretsManagerDriver"
Cohesion: 0.30
Nodes (3): _code(), SecretsManagerDriver, test_secrets_manager_driver()

### Community 33 - "SecretStore"
Cohesion: 0.24
Nodes (4): SecretPath, SecretStore, test_hydrated_value_serves_only_its_own_path(), test_invalid_paths()

### Community 34 - "Mailer"
Cohesion: 0.33
Nodes (3): address_domain(), _list(), Mailer

### Community 35 - "blob.py"
Cohesion: 0.22
Nodes (6): check_s3_bucket_name(), _encode_component(), normalize_blob_path(), parse_blob_uri(), register_blob_driver(), test_memory_driver_env_wins_over_registered_factory()

### Community 38 - "CdnInfo"
Cohesion: 0.31
Nodes (4): CdnInfo, CloudFrontCdnDriver, MemoryCdnDriver, test_cloudfront()

### Community 39 - "test_gcp_drivers"
Cohesion: 0.28
Nodes (5): edge_id(), GcpCdnDriver, GcpCertDriver, test_edge_id(), test_gcp_drivers()

### Community 41 - "test_conformance_dns.py"
Cohesion: 0.36
Nodes (5): run(), test_normalize_cert_domain(), test_normalize_hostname(), test_normalize_record_name(), test_relative_name()

### Community 42 - "json"
Cohesion: 0.38
Nodes (4): _find_up(), _read_deployed(), test_deployed_endpoints_file(), test_deployed_file_shape_errors_fall_through()

### Community 45 - "Server"
Cohesion: 0.33
Nodes (3): Server, servers(), start()

### Community 47 - "test_conformance_blob.py"
Cohesion: 0.70
Nodes (4): run(), test_check_s3_bucket_name(), test_normalize_blob_path(), test_parse_blob_uri()

## Knowledge Gaps
- **1 isolated node(s):** `cloudgear`
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 279 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **13 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Router` connect `Router` to `test_functions.py`, `functions.py`, `test_functions_fetch.py`, `Any`, `test_cdn.py`, `test_remote_call_times_out`, `test_functions_remote.py`, `jwt_auth`, `load_endpoints`?**
  _High betweenness centrality (0.053) - this node is a cross-community bridge._
- **Are the 21 inferred relationships involving `Router` (e.g. with `Serving` and `test_fetch_through_router()`) actually correct?**
  _`Router` has 21 INFERRED edges - model-reasoned connections that need verification._
- **What connects `cloudgear` to the rest of the system?**
  _1 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `TableKey` be split into smaller, more focused modules?**
  _Cohesion score 0.054431960049937576 - nodes in this community are weakly interconnected._
- **Why does `SsmSecretDriver` connect `SsmSecretDriver` to `SecretStore`, `test_secrets.py`, `re`?**
  _High betweenness centrality (0.034) - this node is a cross-community bridge._
- **Should `dns.py` be split into smaller, more focused modules?**
  _Cohesion score 0.05182072829131653 - nodes in this community are weakly interconnected._
- **Why does `BlobStore` connect `BlobStore` to `blob.py`, `GcsBlobDriver`, `MemoryBlobDriver`, `test_cdn.py`, `CertInfo`, `cloudgear/__init__.py`, `S3BlobDriver`?**
  _High betweenness centrality (0.029) - this node is a cross-community bridge._