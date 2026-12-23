# Graph Report - python  (2026-12-23)

## Corpus Check
- 63 files · ~35,428 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 1 file(s) not represented in the graph (top: (none) 1)

## Summary
- 797 nodes · 1942 edges · 38 communities (31 shown, 7 thin omitted)
- Extraction: 87% EXTRACTED · 13% INFERRED · 0% AMBIGUOUS · INFERRED: 254 edges (avg confidence: 0.9)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `248a2612`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Router
- test_dns.py
- test_functions.py
- functions.py
- Table
- Request
- cloudgear (Python)
- test_table.py
- test_functions_remote.py
- .__init__
- fetch.py
- pytest
- Router
- remote.py
- run
- VercelDnsDriver
- Route53DnsDriver
- dns.py
- Record
- test_conformance_dns.py
- GandiDnsDriver
- re
- .__init__
- FakeRoute53
- test_cdn.py
- Any
- FakeGandi
- _read_deployed
- Any
- test_cdn.py
- cloudgear
- test_gcp_drivers
- FakeBoto
- _object_path
- _Path
- normalize_cron
- test_binary_responses_and_prepare

## God Nodes (most connected - your core abstractions)
1. `Router` - 68 edges
2. `router()` - 35 edges
3. `TableKey` - 23 edges
4. `run()` - 23 edges
5. `Record` - 21 edges
6. `VercelDnsDriver` - 20 edges
7. `Request` - 20 edges
8. `echo()` - 20 edges
9. `fetch_path()` - 19 edges
10. `DNS` - 18 edges

## Surprising Connections (you probably didn't know these)
- `cdn` --references--> `register_cert_driver()`  [INFERRED]
  README.md → src/cloudgear/cdn.py
- `cdn` --references--> `register_cdn_driver()`  [INFERRED]
  README.md → src/cloudgear/cdn.py
- `dns` --references--> `register_dns_driver()`  [INFERRED]
  README.md → src/cloudgear/dns.py
- `functions` --references--> `FetchResponse`  [INFERRED]
  README.md → src/cloudgear/fetch.py
- `driver registries` --references--> `register_table_driver()`  [INFERRED]
  README.md → src/cloudgear/table.py

## Import Cycles
- 2-file cycle: `src/cloudgear/fetch.py -> src/cloudgear/functions.py -> src/cloudgear/fetch.py`

## Communities (38 total, 7 thin omitted)

### Community 0 - "Router"
Cohesion: 0.27
Nodes (7): Context, _error(), _invoke(), _remote_call(), Result, _Route, _to_result()

### Community 1 - "test_dns.py"
Cohesion: 0.13
Nodes (13): reset_memory(), _empty(), FakeVercel, memory(), test_vercel_cursor_that_does_not_advance_fails(), test_vercel_follows_the_cursor_with_until(), handler(), test_vercel_lists_with_page_size_and_bearer_token() (+5 more)

### Community 2 - "test_functions.py"
Cohesion: 0.06
Nodes (61): Error, _MalformedPath, Principal, RateLimit, Response, call(), echo(), FakeHeaders (+53 more)

### Community 3 - "functions.py"
Cohesion: 0.12
Nodes (19): build_input(), _dumps(), _gcp_event(), _gcp_headers(), _gcp_response(), _gcp_target(), _loads(), _origin_path() (+11 more)

### Community 4 - "Table"
Cohesion: 0.06
Nodes (25): DynamoDbTableDriver, _from_dynamo(), _to_dynamo(), MemoryTableDriver, _order(), reset_memory_tables(), _check_attribute(), item_bytes() (+17 more)

### Community 5 - "Request"
Cohesion: 0.16
Nodes (4): _Limiter, _normalize_peer(), parse_cookies(), Request

### Community 6 - "cloudgear (Python)"
Cohesion: 0.15
Nodes (10): Cache, cloudgear (Python), core, debug, dns, driver registries, instance, network, registry, stream, database, iam, Table (+2 more)

### Community 7 - "test_table.py"
Cohesion: 0.22
Nodes (9): orders(), test_declaration_is_checked(), test_if_not_exists_keeps_the_first_item(), test_items_are_copied(), test_keys_values_and_sizes_are_checked(), test_nested_none_is_kept(), test_put_get_delete_roundtrip(), test_query_orders_prefixes_and_pages() (+1 more)

### Community 8 - "test_functions_remote.py"
Cohesion: 0.08
Nodes (20): binary_handler(), Credentials, jwks_handler(), make_key(), remote_router(), request(), Server, servers() (+12 more)

### Community 9 - ".__init__"
Cohesion: 0.16
Nodes (13): cdn, _assert_supported(), CdnDriver, Cert, CertDriver, CertInfo, create_cert_driver(), MemoryCertDriver (+5 more)

### Community 10 - "fetch.py"
Cohesion: 0.07
Nodes (33): Deploying with `cloudgear generate`, functions, _add_cdn_digest(), _check_method(), close(), _encode_body(), encode_uri_component(), fetch_path() (+25 more)

### Community 11 - "pytest"
Cohesion: 0.13
Nodes (12): test_unknown_provider(), test_zone_rules(), test_ambiguous_path_needs_a_method(), test_fetch_errors(), test_listen_twice_fails(), test_router_timeout_must_be_positive(), test_urls_when_not_listening_or_remote(), test_binary_sort_keys_take_a_bytes_prefix() (+4 more)

### Community 12 - "Router"
Cohesion: 0.08
Nodes (17): Router, _schedules(), test_dispatch(), test_dispatch_entry_points(), test_malformed_path(), listening(), test_api_domain_and_cdn_kinds(), build() (+9 more)

### Community 13 - "remote.py"
Cohesion: 0.23
Nodes (9): _auth_mode(), call_function(), _is_text_type(), _NoRedirect, _post(), region_from_url(), _result(), serialize_request() (+1 more)

### Community 14 - "run"
Cohesion: 0.06
Nodes (29): Cache, expand(), load(), run(), _address(), test_address(), test_declaration(), test_env_var() (+21 more)

### Community 15 - "VercelDnsDriver"
Cohesion: 0.31
Nodes (4): _quote(), _vercel_record_name(), VercelDnsDriver, test_vercel_errors_name_the_call_but_not_the_token_or_query()

### Community 16 - "Route53DnsDriver"
Cohesion: 0.32
Nodes (6): _gandi_format(), quote_txt(), Route53DnsDriver, with_trailing_dot(), test_route53(), test_route53_find_escapes_wildcards_and_paginates()

### Community 17 - "dns.py"
Cohesion: 0.25
Nodes (13): _clean(), _default_zone(), is_within_zone(), normalize_cert_domain(), normalize_hostname(), normalize_record_name(), _refuse_segments(), relative_name() (+5 more)

### Community 18 - "Record"
Cohesion: 0.15
Nodes (9): create_dns_driver(), create_memory_driver(), DNS, DnsDriver, MemoryDnsDriver, Record, test_memory_shared_and_zone_checks(), test_token_source_once_and_retry() (+1 more)

### Community 19 - "test_conformance_dns.py"
Cohesion: 0.23
Nodes (6): FakeVercelApi, run(), test_normalize_cert_domain(), test_normalize_hostname(), test_normalize_record_name(), test_vercel()

### Community 20 - "GandiDnsDriver"
Cohesion: 0.17
Nodes (5): GandiDnsDriver, _NoRedirect, test_gandi(), test_gandi_does_not_follow_redirects(), test_gandi_status_from_injected_opener_fails()

### Community 21 - "re"
Cohesion: 0.39
Nodes (6): run(), test_check_s3_bucket_name(), test_get_text(), test_normalize_blob_path(), test_parse_blob_uri(), test_relative_name()

### Community 22 - ".__init__"
Cohesion: 0.20
Nodes (3): Serving, _check_artifact(), _RemoteConfig

### Community 24 - "test_cdn.py"
Cohesion: 0.18
Nodes (13): CDN, CdnInfo, create_cdn_driver(), MemoryCdnDriver, cert(), test_fetch_bucket_object(), test_fetch_option_and_router_checks(), test_fetch_through_router() (+5 more)

### Community 25 - "Any"
Cohesion: 0.23
Nodes (5): EventInfo, _lambda_response(), _method(), handler(), ready()

### Community 27 - "_read_deployed"
Cohesion: 0.29
Nodes (5): _find_up(), _read_deployed(), _serves_router(), test_deployed_endpoints_file(), test_deployed_file_shape_errors_fall_through()

### Community 28 - "Any"
Cohesion: 0.18
Nodes (5): AcmCertDriver, _boto(), CloudFrontCdnDriver, _GoogleRequester, test_cloudfront()

### Community 29 - "test_cdn.py"
Cohesion: 0.14
Nodes (5): reset_memory(), FakeAcm, isolate(), test_acm(), test_google_requester_paths()

### Community 31 - "test_gcp_drivers"
Cohesion: 0.28
Nodes (5): edge_id(), GcpCdnDriver, GcpCertDriver, test_edge_id(), test_gcp_drivers()

### Community 33 - "_object_path"
Cohesion: 0.25
Nodes (5): _object_path(), Resolver, urljoin_origin(), test_object_path(), test_object_path_replaces_lone_surrogates()

### Community 35 - "normalize_cron"
Cohesion: 0.33
Nodes (6): _cron_value(), _is_js_space(), _js_fields(), _js_strip(), normalize_cron(), _parse_cron_field()

## Knowledge Gaps
- **1 isolated node(s):** `cloudgear`
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 205 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **7 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Router` connect `Router` to `Router`, `test_functions.py`, `functions.py`, `test_binary_responses_and_prepare`, `test_functions_remote.py`, `fetch.py`, `pytest`, `run`, `.__init__`, `test_cdn.py`, `Any`?**
  _High betweenness centrality (0.104) - this node is a cross-community bridge._
- **Are the 36 inferred relationships involving `Router` (e.g. with `Serving` and `test_resolver_builds_the_path_and_query()`) actually correct?**
  _`Router` has 36 INFERRED edges - model-reasoned connections that need verification._
- **What connects `cloudgear` to the rest of the system?**
  _1 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `test_dns.py` be split into smaller, more focused modules?**
  _Cohesion score 0.13438735177865613 - nodes in this community are weakly interconnected._
- **Why does `run()` connect `run` to `pytest`, `Table`, `re`?**
  _High betweenness centrality (0.054) - this node is a cross-community bridge._
- **Should `test_functions.py` be split into smaller, more focused modules?**
  _Cohesion score 0.05570611261668172 - nodes in this community are weakly interconnected._
- **Why does `TableKey` connect `Table` to `run`?**
  _High betweenness centrality (0.035) - this node is a cross-community bridge._