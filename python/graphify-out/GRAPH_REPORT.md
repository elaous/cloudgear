# Graph Report - python  (2026-12-12)

## Corpus Check
- 63 files · ~32,131 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 315 nodes · 697 edges · 9 communities (8 shown, 1 thin omitted)
- Extraction: 91% EXTRACTED · 9% INFERRED · 0% AMBIGUOUS · INFERRED: 65 edges (avg confidence: 0.9)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `eba73034`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- Router
- run
- test_functions.py
- functions.py
- Table
- Request
- .url
- Cache
- FakeHeaders

## God Nodes (most connected - your core abstractions)
1. `Router` - 36 edges
2. `router()` - 30 edges
3. `run()` - 23 edges
4. `Table` - 18 edges
5. `echo()` - 17 edges
6. `call()` - 13 edges
7. `Cache` - 12 edges
8. `_error()` - 12 edges
9. `load()` - 12 edges
10. `Request` - 11 edges

## Surprising Connections (you probably didn't know these)
- `test_artifact_options_are_checked()` --uses--> `Router`  [INFERRED]
  tests/test_functions.py → src/cloudgear/functions.py
- `driver registries` --references--> `register_table_driver()`  [INFERRED]
  README.md → src/cloudgear/table.py
- `test_authenticator()` --uses--> `Principal`  [INFERRED]
  tests/test_functions.py → src/cloudgear/functions.py
- `test_async_failures_raise_for_retry()` --uses--> `Error`  [INFERRED]
  tests/test_functions.py → src/cloudgear/functions.py
- `test_responses_and_errors()` --uses--> `Error`  [INFERRED]
  tests/test_functions.py → src/cloudgear/functions.py

## Import Cycles
- None detected.

## Communities (9 total, 1 thin omitted)

### Community 0 - "Router"
Cohesion: 0.07
Nodes (25): build_input(), Context, _dumps(), _error(), _gcp_headers(), _gcp_response(), _gcp_target(), _invoke() (+17 more)

### Community 1 - "run"
Cohesion: 0.07
Nodes (27): expand(), load(), run(), declare(), rate_limited(), test_rate_limit(), test_routes(), Recording (+19 more)

### Community 2 - "test_functions.py"
Cohesion: 0.10
Nodes (43): Response, call(), echo(), FakeRequest, gcp_router(), http_event(), invoke_event(), router() (+35 more)

### Community 3 - "functions.py"
Cohesion: 0.07
Nodes (20): _cron_value(), Error, EventInfo, _gcp_event(), _is_js_space(), _js_fields(), _js_strip(), _loads() (+12 more)

### Community 4 - "Table"
Cohesion: 0.12
Nodes (8): _check_attribute(), item_bytes(), QueryResult, Table, TableDriver, TableKey, TableSchema, _text()

### Community 5 - "Request"
Cohesion: 0.10
Nodes (7): _check_artifact(), _Limiter, parse_cookies(), RateLimit, _RemoteConfig, Request, test_rate_limit_bounds_clients()

### Community 6 - ".url"
Cohesion: 0.07
Nodes (13): Cache, cdn, cloudgear (Python), core, debug, Deploying with `cloudgear generate`, dns, driver registries (+5 more)

### Community 7 - "Cache"
Cohesion: 0.22
Nodes (5): Cache, _address(), test_address(), test_declaration(), test_env_var()

## Knowledge Gaps
- **1 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Router` connect `Router` to `run`, `test_functions.py`, `functions.py`, `Request`, `.url`?**
  _High betweenness centrality (0.201) - this node is a cross-community bridge._
- **Are the 8 inferred relationships involving `Router` (e.g. with `declare()` and `rate_limited()`) actually correct?**
  _`Router` has 8 INFERRED edges - model-reasoned connections that need verification._
- **Should `Router` be split into smaller, more focused modules?**
  _Cohesion score 0.07244843997884717 - nodes in this community are weakly interconnected._
- **Why does `run()` connect `run` to `functions.py`, `Cache`?**
  _High betweenness centrality (0.116) - this node is a cross-community bridge._
- **Are the 4 inferred relationships involving `Table` (e.g. with `test_declaration()` and `test_env_var()`) actually correct?**
  _`Table` has 4 INFERRED edges - model-reasoned connections that need verification._
- **Should `run` be split into smaller, more focused modules?**
  _Cohesion score 0.06966618287373004 - nodes in this community are weakly interconnected._
- **Why does `Table` connect `Table` to `run`?**
  _High betweenness centrality (0.069) - this node is a cross-community bridge._