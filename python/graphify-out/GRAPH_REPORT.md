# Graph Report - python  (2026-12-13)

## Corpus Check
- 63 files · ~33,990 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 1 file(s) not represented in the graph (top: (none) 1)

## Summary
- 739 nodes · 1803 edges · 35 communities (30 shown, 5 thin omitted)
- Extraction: 87% EXTRACTED · 13% INFERRED · 0% AMBIGUOUS · INFERRED: 238 edges (avg confidence: 0.9)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `f3db3661`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Router
- re
- test_functions.py
- functions.py
- Table
- Request
- cloudgear (Python)
- Cache
- test_functions_remote.py
- .__init__
- fetch.py
- pytest
- Router
- remote.py
- .url
- test_dns.py
- Route53DnsDriver
- dns.py
- Record
- test_conformance_mail.py
- GandiDnsDriver
- run
- .__init__
- FakeRoute53
- test_cdn.py
- Any
- test_dns.py
- test_gandi_does_not_follow_redirects
- Any
- CertInfo
- cloudgear
- test_gcp_drivers
- FakeBoto
- _object_path
- _Path

## God Nodes (most connected - your core abstractions)
1. `Router` - 68 edges
2. `router()` - 35 edges
3. `TableKey` - 23 edges
4. `run()` - 23 edges
5. `Request` - 20 edges
6. `echo()` - 20 edges
7. `fetch_path()` - 19 edges
8. `Result` - 18 edges
9. `DNS` - 18 edges
10. `Table` - 18 edges

## Surprising Connections (you probably didn't know these)
- `cdn` --references--> `register_cert_driver()`  [INFERRED]
  README.md → src/cloudgear/cdn.py
- `cdn` --references--> `register_cdn_driver()`  [INFERRED]
  README.md → src/cloudgear/cdn.py
- `functions` --references--> `FetchResponse`  [INFERRED]
  README.md → src/cloudgear/fetch.py
- `test_rate_limit_bounds_clients()` --uses--> `RateLimit`  [INFERRED]
  tests/test_functions.py → src/cloudgear/functions.py
- `test_mode_follows_endpoints()` --uses--> `Router`  [INFERRED]
  tests/test_functions_remote.py → src/cloudgear/functions.py

## Import Cycles
- 2-file cycle: `src/cloudgear/fetch.py -> src/cloudgear/functions.py -> src/cloudgear/fetch.py`

## Communities (35 total, 5 thin omitted)

### Community 0 - "Router"
Cohesion: 0.28
Nodes (6): _error(), _invoke(), _remote_call(), Result, _Route, _to_result()

### Community 1 - "re"
Cohesion: 0.23
Nodes (8): key_of(), Noop, options_of(), snake(), _table_name(), test_declaration(), test_operation(), test_table_name()

### Community 2 - "test_functions.py"
Cohesion: 0.06
Nodes (59): Error, _MalformedPath, Principal, Response, call(), echo(), FakeHeaders, FakeRequest (+51 more)

### Community 3 - "functions.py"
Cohesion: 0.10
Nodes (21): _cron_value(), _gcp_event(), _gcp_headers(), _gcp_response(), _gcp_target(), _is_js_space(), _js_fields(), _js_strip() (+13 more)

### Community 4 - "Table"
Cohesion: 0.07
Nodes (15): DynamoDbTableDriver, _from_dynamo(), _to_dynamo(), MemoryTableDriver, _order(), _check_attribute(), item_bytes(), QueryResult (+7 more)

### Community 5 - "Request"
Cohesion: 0.23
Nodes (3): _Limiter, parse_cookies(), Request

### Community 6 - "cloudgear (Python)"
Cohesion: 0.15
Nodes (10): Cache, cloudgear (Python), core, debug, dns, driver registries, instance, network, registry, stream, database, iam, Table (+2 more)

### Community 7 - "Cache"
Cohesion: 0.25
Nodes (5): Cache, _address(), test_address(), test_declaration(), test_env_var()

### Community 8 - "test_functions_remote.py"
Cohesion: 0.08
Nodes (24): function_handler(), jwks_handler(), make_key(), remote_router(), request(), Server, servers(), start() (+16 more)

### Community 9 - ".__init__"
Cohesion: 0.16
Nodes (9): cdn, _assert_supported(), CdnDriver, Cert, CertDriver, create_cdn_driver(), create_cert_driver(), register_cdn_driver() (+1 more)

### Community 10 - "fetch.py"
Cohesion: 0.06
Nodes (37): Deploying with `cloudgear generate`, functions, _add_cdn_digest(), _check_method(), close(), _encode_body(), encode_uri_component(), fetch_path() (+29 more)

### Community 11 - "pytest"
Cohesion: 0.06
Nodes (30): reset_memory_tables(), respond_bytes(), run(), test_check_s3_bucket_name(), test_get_text(), test_normalize_blob_path(), test_parse_blob_uri(), test_ambiguous_path_needs_a_method() (+22 more)

### Community 12 - "Router"
Cohesion: 0.09
Nodes (8): Router, test_api_domain_and_cdn_kinds(), build(), test_fetch_path_to_function_url_uses_invoke_protocol(), binary_handler(), test_default_credentials_are_resolved_once(), test_remote_keeps_binary_bodies(), test_remote_keeps_invalid_utf8_text_bodies()

### Community 13 - "remote.py"
Cohesion: 0.18
Nodes (9): _auth_mode(), call_function(), _is_text_type(), _NoRedirect, _post(), region_from_url(), _result(), serialize_request() (+1 more)

### Community 14 - ".url"
Cohesion: 0.14
Nodes (15): RateLimit, load(), declare(), GcpRequest, rate_limited(), test_body_limit(), test_body_limit_does_not_count_against_the_rate_limit(), test_dispatch() (+7 more)

### Community 15 - "test_dns.py"
Cohesion: 0.42
Nodes (3): DNS, test_memory_shared_and_zone_checks(), test_token_source_once_and_retry()

### Community 16 - "Route53DnsDriver"
Cohesion: 0.32
Nodes (6): _gandi_format(), quote_txt(), Route53DnsDriver, with_trailing_dot(), test_route53(), test_route53_find_escapes_wildcards_and_paginates()

### Community 17 - "dns.py"
Cohesion: 0.16
Nodes (16): _find_up(), _read_deployed(), _serves_router(), _clean(), _default_zone(), is_wildcard_domain(), is_within_zone(), normalize_cert_domain() (+8 more)

### Community 18 - "Record"
Cohesion: 0.20
Nodes (5): create_dns_driver(), create_memory_driver(), DnsDriver, MemoryDnsDriver, Record

### Community 19 - "test_conformance_mail.py"
Cohesion: 0.24
Nodes (7): options_of(), Recording, shape(), test_address_domain(), test_mailer(), test_send(), test_sender()

### Community 20 - "GandiDnsDriver"
Cohesion: 0.29
Nodes (3): GandiDnsDriver, test_gandi(), test_gandi_status_from_injected_opener_fails()

### Community 21 - "run"
Cohesion: 0.17
Nodes (6): expand(), run(), Recording, test_bus(), test_names(), test_publish()

### Community 22 - ".__init__"
Cohesion: 0.20
Nodes (3): Serving, _check_artifact(), _RemoteConfig

### Community 24 - "test_cdn.py"
Cohesion: 0.19
Nodes (10): CDN, CdnInfo, MemoryCdnDriver, cert(), test_fetch_bucket_object(), test_fetch_option_and_router_checks(), test_fetch_through_router(), test_fetch_timeout_override_and_validation() (+2 more)

### Community 25 - "Any"
Cohesion: 0.23
Nodes (8): Context, _dumps(), EventInfo, _lambda_response(), _method(), handler(), ready(), _synthetic_request()

### Community 26 - "test_dns.py"
Cohesion: 0.15
Nodes (6): reset_memory(), FakeGandi, memory(), test_gandi_api_key_argument_and_token_precedence(), test_unknown_provider(), test_zone_rules()

### Community 28 - "Any"
Cohesion: 0.16
Nodes (5): _boto(), CloudFrontCdnDriver, _GoogleRequester, test_cloudfront(), test_google_requester_paths()

### Community 29 - "CertInfo"
Cohesion: 0.21
Nodes (6): AcmCertDriver, CertInfo, MemoryCertDriver, FakeAcm, test_acm(), test_status_url_through_memory()

### Community 31 - "test_gcp_drivers"
Cohesion: 0.28
Nodes (5): edge_id(), GcpCdnDriver, GcpCertDriver, test_edge_id(), test_gcp_drivers()

### Community 33 - "_object_path"
Cohesion: 0.24
Nodes (6): _object_path(), reset_memory(), urljoin_origin(), isolate(), test_object_path(), test_object_path_replaces_lone_surrogates()

## Knowledge Gaps
- **1 isolated node(s):** `cloudgear`
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 191 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **5 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Router` connect `Router` to `Router`, `test_functions.py`, `functions.py`, `test_functions_remote.py`, `fetch.py`, `pytest`, `.url`, `.__init__`, `test_cdn.py`, `Any`?**
  _High betweenness centrality (0.121) - this node is a cross-community bridge._
- **Are the 36 inferred relationships involving `Router` (e.g. with `Serving` and `test_fetch_through_router()`) actually correct?**
  _`Router` has 36 INFERRED edges - model-reasoned connections that need verification._
- **What connects `cloudgear` to the rest of the system?**
  _1 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `test_functions.py` be split into smaller, more focused modules?**
  _Cohesion score 0.05960705960705961 - nodes in this community are weakly interconnected._
- **Why does `run()` connect `run` to `re`, `functions.py`, `Cache`, `pytest`, `.url`, `test_conformance_mail.py`?**
  _High betweenness centrality (0.054) - this node is a cross-community bridge._
- **Should `functions.py` be split into smaller, more focused modules?**
  _Cohesion score 0.10344827586206896 - nodes in this community are weakly interconnected._
- **Why does `TableKey` connect `Table` to `re`?**
  _High betweenness centrality (0.040) - this node is a cross-community bridge._