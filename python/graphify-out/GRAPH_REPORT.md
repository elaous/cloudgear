# Graph Report - python  (2026-12-13)

## Corpus Check
- 63 files · ~33,111 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 1 file(s) not represented in the graph (top: (none) 1)

## Summary
- 660 nodes · 1581 edges · 31 communities (25 shown, 6 thin omitted)
- Extraction: 90% EXTRACTED · 10% INFERRED · 0% AMBIGUOUS · INFERRED: 164 edges (avg confidence: 0.9)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `e0047ed1`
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
- cdn.py
- fetch.py
- pytest
- Any
- remote.py
- load
- test_dns.py
- Route53DnsDriver
- dns.py
- Record
- test_conformance_mail.py
- GandiDnsDriver
- run
- .__init__
- FakeRoute53
- normalize_cron
- handler
- FakeGandi
- test_gandi_does_not_follow_redirects
- register_dns_driver
- memory
- cloudgear

## God Nodes (most connected - your core abstractions)
1. `Router` - 53 edges
2. `router()` - 32 edges
3. `TableKey` - 23 edges
4. `run()` - 23 edges
5. `Request` - 20 edges
6. `echo()` - 19 edges
7. `fetch_path()` - 18 edges
8. `Result` - 18 edges
9. `Table` - 18 edges
10. `Record` - 17 edges

## Surprising Connections (you probably didn't know these)
- `cdn` --references--> `register_cert_driver()`  [INFERRED]
  README.md → src/cloudgear/cdn.py
- `cdn` --references--> `register_cdn_driver()`  [INFERRED]
  README.md → src/cloudgear/cdn.py
- `dns` --references--> `register_dns_driver()`  [INFERRED]
  README.md → src/cloudgear/dns.py
- `functions` --references--> `FetchResponse`  [INFERRED]
  README.md → src/cloudgear/fetch.py
- `test_mode_follows_endpoints()` --uses--> `Router`  [INFERRED]
  tests/test_functions_remote.py → src/cloudgear/functions.py

## Import Cycles
- 2-file cycle: `src/cloudgear/fetch.py -> src/cloudgear/functions.py -> src/cloudgear/fetch.py`

## Communities (31 total, 6 thin omitted)

### Community 0 - "Router"
Cohesion: 0.19
Nodes (10): Context, _error(), EventInfo, _invoke(), Principal, _remote_call(), Result, _Route (+2 more)

### Community 1 - "re"
Cohesion: 0.22
Nodes (8): key_of(), Noop, options_of(), snake(), _table_name(), test_declaration(), test_operation(), test_table_name()

### Community 2 - "test_functions.py"
Cohesion: 0.06
Nodes (55): Error, _MalformedPath, RateLimit, respond_bytes(), Response, call(), echo(), FakeHeaders (+47 more)

### Community 3 - "functions.py"
Cohesion: 0.15
Nodes (11): _dumps(), _gcp_event(), _gcp_headers(), _gcp_response(), _gcp_target(), _lambda_response(), _origin_path(), handler() (+3 more)

### Community 4 - "Table"
Cohesion: 0.07
Nodes (15): DynamoDbTableDriver, _from_dynamo(), _to_dynamo(), MemoryTableDriver, _order(), _check_attribute(), item_bytes(), QueryResult (+7 more)

### Community 5 - "Request"
Cohesion: 0.16
Nodes (5): _Limiter, parse_cookies(), parse_query(), Request, _unescape()

### Community 6 - "cloudgear (Python)"
Cohesion: 0.20
Nodes (8): Cache, cloudgear (Python), core, debug, driver registries, instance, network, registry, stream, database, iam, Table, register_table_driver()

### Community 7 - "Cache"
Cohesion: 0.22
Nodes (5): Cache, _address(), test_address(), test_declaration(), test_env_var()

### Community 8 - "test_functions_remote.py"
Cohesion: 0.05
Nodes (30): _Path, binary_handler(), Credentials, function_handler(), jwks_handler(), make_key(), remote_router(), request() (+22 more)

### Community 9 - "cdn.py"
Cohesion: 0.06
Nodes (26): cdn, AcmCertDriver, _assert_supported(), _boto(), CDN, CdnDriver, CdnInfo, Cert (+18 more)

### Community 10 - "fetch.py"
Cohesion: 0.07
Nodes (29): Deploying with `cloudgear generate`, functions, _add_cdn_digest(), _check_method(), close(), _encode_body(), encode_uri_component(), fetch_path() (+21 more)

### Community 11 - "pytest"
Cohesion: 0.09
Nodes (23): reset_memory_tables(), run(), test_check_s3_bucket_name(), test_get_text(), test_normalize_blob_path(), test_parse_blob_uri(), FakeBoto, ClientError (+15 more)

### Community 12 - "Any"
Cohesion: 0.11
Nodes (7): build_input(), _loads(), parse_body(), _plain_input(), _read_body(), _reason(), _reject_constant()

### Community 13 - "remote.py"
Cohesion: 0.18
Nodes (9): _auth_mode(), call_function(), _is_text_type(), _NoRedirect, _post(), region_from_url(), _result(), serialize_request() (+1 more)

### Community 14 - "load"
Cohesion: 0.22
Nodes (10): expand(), load(), declare(), rate_limited(), test_body_limit(), test_dispatch(), test_normalize_cron(), test_rate_limit() (+2 more)

### Community 15 - "test_dns.py"
Cohesion: 0.27
Nodes (5): DNS, test_memory_shared_and_zone_checks(), test_token_source_once_and_retry(), test_unknown_provider(), test_zone_rules()

### Community 16 - "Route53DnsDriver"
Cohesion: 0.32
Nodes (6): _gandi_format(), quote_txt(), Route53DnsDriver, with_trailing_dot(), test_route53(), test_route53_find_escapes_wildcards_and_paginates()

### Community 17 - "dns.py"
Cohesion: 0.32
Nodes (11): _clean(), _default_zone(), is_wildcard_domain(), is_within_zone(), normalize_cert_domain(), normalize_hostname(), normalize_record_name(), relative_name() (+3 more)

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
Cohesion: 0.25
Nodes (5): run(), Recording, test_bus(), test_names(), test_publish()

### Community 22 - ".__init__"
Cohesion: 0.20
Nodes (3): Serving, _check_artifact(), _RemoteConfig

### Community 24 - "normalize_cron"
Cohesion: 0.33
Nodes (6): _cron_value(), _is_js_space(), _js_fields(), _js_strip(), normalize_cron(), _parse_cron_field()

### Community 25 - "handler"
Cohesion: 0.33
Nodes (3): _method(), handler(), ready()

## Knowledge Gaps
- **1 isolated node(s):** `cloudgear`
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 166 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **6 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Router` connect `Router` to `test_functions.py`, `functions.py`, `test_functions_remote.py`, `fetch.py`, `Any`, `load`, `.__init__`, `handler`?**
  _High betweenness centrality (0.102) - this node is a cross-community bridge._
- **Are the 22 inferred relationships involving `Router` (e.g. with `Serving` and `declare()`) actually correct?**
  _`Router` has 22 INFERRED edges - model-reasoned connections that need verification._
- **What connects `cloudgear` to the rest of the system?**
  _1 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `test_functions.py` be split into smaller, more focused modules?**
  _Cohesion score 0.05981981981981982 - nodes in this community are weakly interconnected._
- **Why does `run()` connect `run` to `re`, `Cache`, `pytest`, `load`, `test_conformance_mail.py`?**
  _High betweenness centrality (0.056) - this node is a cross-community bridge._
- **Should `Table` be split into smaller, more focused modules?**
  _Cohesion score 0.07191316146540028 - nodes in this community are weakly interconnected._
- **Why does `TableKey` connect `Table` to `re`?**
  _High betweenness centrality (0.047) - this node is a cross-community bridge._