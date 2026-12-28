# Status page generator: plan

Plan only: nothing here is built.

## Goal

One command SHOULD give a service that cloudgear deploys two status pages, hosted apart from the service:

| Page | Audience | Fed by |
|---|---|---|
| Products | users, public | `products.json` |
| Cloud services | the operator only | `internal.json` |

It belongs in cloudgear because cloudgear already reads the service's config (public routes, CDN domains) and deploys everything the pages need: a scheduled function, a bucket, a CDN, a certificate and DNS records.

```mermaid
flowchart LR
  J[products.json and internal.json] --> C[Checker, every minute, another region]
  C -->|GET hc_url| S[Service health checks]
  C --> P[Public bucket, CDN] --> U[Users]
  C --> Q[Private bucket] --> O[Operator only]
```

## Input

Each file is a JSON list, and nothing else decides what is checked:

```json
[
  { "name": "Web app", "hc_url": "https://app.example.com/readyz" },
  { "name": "API", "hc_url": "https://api.example.com/healthz" }
]
```

- `name` MUST be the only input field a page shows; beside it go state, history, incidents and the check time. Pages MUST NOT show URLs, resource names, regions or error text.
- Nothing from `internal.json` (names, URLs, history or incidents) MUST appear in the public page or its data. Checker state and history MUST live in the private bucket; the public bucket holds only the public page.
- `hc_url` MUST be `https`. The checker MUST NOT follow redirects.
- `cloudgear status init` SHOULD fill both files with candidates from `cloudgear.prototxt` (CDN domains, public `GET` routes named `healthz` or `readyz`). A later run MUST keep the operator's edits.
- The checker MUST NOT call any route that is not listed, because a route can have side effects.

## Health checks

The pages are only as good as the checks behind them, so the Go runtime SHOULD gain a small `health` package:

- `healthz`: the process serves requests.
- `readyz`: every named check passes; 200, else 503.
- A body holds `ok` or `fail` and nothing else.
- A check MUST only read. It MUST NOT write objects, send messages or call a paid or rate-limited service.
- Per-dependency routes MUST require a bearer token and answer 404 without it. There is one token per origin, kept in the checker's secrets and not in the JSON files. The checker sends it only to that origin's `internal.json` URLs, sends none to an origin without one, and never writes it to a page or log.
- Results SHOULD be cached for a few seconds.

Go comes first. Other languages SHOULD follow only when a user of them asks.

## Commands

| Command | Does |
|---|---|
| `cloudgear status init --config cloudgear.prototxt --dir status/` | writes a cloudgear app: `setup.go`, `products.json`, `internal.json` |
| `cloudgear status preview --dir status/` | runs the generated app's own checker once, as a separate program that needs the Go toolchain, and writes both pages to local files; deploys nothing |
| `cloudgear status incident open\|update\|resolve` | edits the incident list shown on a page |

The generated app is deployed with the usual `generate`, `plan` and `apply`, with its own state.

## Behaviour

- **Checker:** one scheduled function, every minute, one run at a time, checks in parallel with a 10 second timeout each. An entry is down after two failures in a row and up after one success.
- **History:** per entry, checks passed and failed per day, kept for 90 days.
- **Pages:** HTML rendered by the checker with Xangô and Gojiberry component styles. They MUST read without JavaScript, set no cookie and load nothing from a third party.
- **Stale data:** a page MUST show when it was last checked. A small script of its own MUST mark the page unknown when that is older than five minutes, so a dead checker does not look healthy.
- **Caching:** the public objects need `Cache-Control: max-age=60`. The CDN's cache policy would otherwise keep a page for a day, and `BlobStore.Put` in the Go runtime has no way to set the header yet.
- **Logs:** error codes and scrubbed text only, as elsewhere in cloudgear.

## Hosting apart

- The status app MUST run in another region than the service, with its own state, and SHOULD use another cloud account.
- Another provider is not possible yet: scheduled functions deploy to AWS only.
- DNS stays a shared dependency unless the status page uses another zone.

## The internal page

- It MUST be written to a private bucket that no CDN reads.
- First version: the operator opens it from their own machine with cloud credentials.
- Later: a route that serves it behind a passkey sign-in (Gojiberry `auth/passkey`, with stores in the private bucket), enrolled with a one-time code from the CLI. Until then it MUST NOT be reachable from the internet.

## Licence

cloudgear is MIT. Xangô and Gojiberry are AGPL-3.0. The renderer MUST live in its own Go module so that the CLI and the other packages do not depend on AGPL code. The generated checker app imports it, so anyone who deploys that app gets the AGPL terms for it unless the author of those libraries grants otherwise. This is the author's decision to make before the first release.

## Alternative

[Gatus](https://github.com/TwiN/gatus) (Go, Apache-2.0) is a ready-made status page driven by a config file. It could be used today, but it needs a running server, has its own interface and does not read cloudgear's config.

## Phases

| # | Phase | Done when |
|---|---|---|
| 1 | `health` package in the Go runtime | a failing check answers 503 with no detail; the token routes answer 404 without it |
| 2 | Checker, renderer and `status preview` | both pages render locally from the two files; nothing from the internal file appears in the public one |
| 3 | `status init`, `Cache-Control` on `Put`, deploy example | a change of state shows on the public page within five minutes |
| 4 | Incidents | open, update and resolve show on the page |
| 5 | Passkey sign-in for the internal page | a request without a session gets nothing |
| 6 | Optional e-mail alert on a change of state (`@cloudgear/mail`) | one message per change |
