# Conformance fixtures

Each JSON file holds cases that the TypeScript, Go and Python runtimes MUST all pass.
The TypeScript package is the oracle: a case MUST pass `bun test` before it is added.

| Fixture | TypeScript runner | Go runner | Python runner |
| --- | --- | --- | --- |
| `dns.json` | `tests/conformance-dns.test.ts` | `pkg/dns/conformance_test.go` | `python/tests/test_conformance_dns.py` |

An `error` value is a substring of the expected message. New fixtures SHOULD cover behaviour the three implementations could drift on: input normalisation, validation and error texts.
