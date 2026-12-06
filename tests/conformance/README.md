# Conformance fixtures

Each JSON file holds cases that the TypeScript, Go and Python runtimes MUST all pass.
The TypeScript package is the oracle: a case MUST pass `bun test` before it is added.

| Fixture | TypeScript runner | Go runner | Python runner |
| --- | --- | --- | --- |
| `dns.json` | `tests/conformance-dns.test.ts` | `pkg/dns/conformance_test.go` | `python/tests/test_conformance_dns.py` |
| `cdn.json` | `tests/conformance-cdn-secrets.test.ts` | `pkg/cdn/conformance_test.go` | `python/tests/test_conformance_cdn_secrets.py` |
| `secrets.json` | `tests/conformance-cdn-secrets.test.ts` | `pkg/secrets/conformance_test.go` | `python/tests/test_conformance_cdn_secrets.py` |
| `functions.json` | `tests/conformance-functions.test.ts` | `pkg/functions/conformance_test.go` | `python/tests/test_conformance_functions.py` |

An `error` value is a substring of the expected message. New fixtures SHOULD cover behaviour the three implementations could drift on: input normalisation, validation and error texts.

A lone `%` in a CDN object path is left out of `cdn.json`: TypeScript keeps it raw, while Go and Python escape it to `%25` because their HTTP clients reject a malformed escape.

JSON cannot carry a lone surrogate, so `cdn.json` omits it; Python replaces it with U+FFFD like TypeScript, and a Python unit test covers it. `error` is a substring of the message, so only that part of an error text is contractual.
