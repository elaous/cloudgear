# A Go cloudgear CLI, with a library per language

## Status

The port is complete. The Go CLI (`cli/`) replaced the TypeScript CLI and analyzer, which are removed from this
repository; the TypeScript libraries under `ts/packages/` stay. This document is now a record of what the owner
decided, the architecture, and the port plan as it was written. Sections on the port plan and on open questions
describe the state before the port and are kept for history; where they disagree with the code, the code is right.

## Where the port stands

The Go CLI reached parity with the TypeScript CLI for `generate`, `plan` (with `--permissions`), `apply`,
`destroy`, `check-dns`, `state`, `import`, `secrets`, `invalidate` and `dump-distributions`, for its drivers (AWS,
GCP, Neon and DNS) and for TypeScript setups. Parity was checked against outputs the TypeScript CLI recorded: the corpus under `tests/oracle*/`, and the
command-line goldens in `cli/cmd/cloudgear/testdata/` and `cli/internal/generate/testdata/bundle-hashes.json`.
The recorders (`scripts/oracle-*.ts`, `scripts/bundle-hashes.ts`) were removed with the TypeScript CLI; they remain
in git history. Anyone who changes an oracle MUST edit the golden by hand and say why in the pull request.

Debug output. When `CG_DEBUG` is `1`, `true`, `yes` or `on` (any case, read on every call, as in `ts/packages/debug`
and `go/debug`), `apply` and `destroy` MUST write one `[cg:debug HH:MM:SS.mmm] cli: ...` line to stderr per
decision: the plan size, a protection refusal, each skipped action, and each executed step with its driver, action,
name, duration and result. Debug lines MUST NOT go to stdout, so stdout and the goldens do not change. The lines
carry only types, names and durations, so they hold no secrets. They come from the `Debug` hook of
`apply.Options`, built by `internal/debuglog`.

Nothing the TypeScript CLI did remains unported. Every command, the stored-secrets check and every apply driver the
TypeScript CLI had are ported, as are the DynamoDB, SES, RDS and Route 53 zone drivers; `generate` reads TypeScript, Go and Python setups (see "The Go front end" and "The Python front end"). For the record, the approaches that were rejected: the first had the CLI read a `.polymorph` file; the owner rejected that, because a second
schema language defeats the purpose of writing infrastructure in real code. The second had Go and Python
setups dump their declarations by running them; this version replaces that with one static analyzer in Go,
after a measurement (below) showed that, for the test corpus, the TypeScript analyzer needs name resolution and
not type inference; the measurement is a start and not a proof (see its limits). Polymorph's
language, schema, evaluator, generators and access checks are therefore legacy, and
`docs/foreign-handlers.md` and `docs/go-runtime.md` in the polymorph repository MUST be marked superseded when
this is adopted.

## What the owner decided

- The setup is written in the project's own language, as real code: `setup.ts`, `setup.py` or `setup.go`.
  There is no neutral language and no schema a user writes. `cloudgear.prototxt` stays what it is today: a
  reviewable, committed configuration that `generate` writes and `plan` and `apply` read.
- The CLI is a Go program named `cloudgear`: `generate`, `plan`, `apply`, `import`, `destroy`, `state`,
  `check-dns`, `invalidate`, `dump-distributions`, `secrets` and the drivers for every provider. It ships as one
  binary and needs no Node, Python or Go toolchain to analyze, plan and apply (TypeScript handlers still need
  Bun to be bundled; see "The settings a function bakes in").
- `generate` is one static analyzer in Go, covering TypeScript, Python and Go (confirmed by the owner on
  28 November 2026). It resolves names itself and writes the prototxt. The Go binary never runs the user's
  code. Proposed, not yet accepted by the owner: parsing with the tree-sitter modules that are translated to pure
  Go (`github.com/cgofree/tree-sitter` and its grammars, open question 5), and building with Go 1.26.12 or later.
  The Go front end is an intentional exception: the owner decided it MUST parse with the standard library
  (`go/parser`, `go/ast`, `go/token`; parse only, no type checking, no new dependency), so the tree-sitter text
  below does not apply to it. The Python front end parses with `github.com/cgofree/tree-sitter-python`, the grammar
  family the TypeScript front end uses; it never invokes a Python interpreter and needs no Python toolchain.
- The proto of the configuration is under buf (`proto/cloudgear/config/v1/config.proto`, merged in cloudgear
  PR 110). The Go types are generated from it with `buf generate`; the analyzer builds that message and a
  canonical text emitter writes it.
- The runtime library of each language is ported and served in that language's ecosystem: GitHub only (see
  [install.md](install.md)): tarballs on GitHub Releases for TypeScript, a tagged Go module, a git install for Python. Each library holds both halves, as the TypeScript packages do:
  the declarations a setup uses (`new BlobStore("aws", ...)`) and the clients that handler code calls.
- The state format stays compatible: a state last applied by the TypeScript CLI, from equivalent inputs, MUST
  plan as no change in the Go CLI, and a Go `apply` MUST leave a state the TypeScript CLI reads for as long as
  both exist. The TypeScript CLI MUST NOT be removed before the Go CLI reaches parity; parity was recorded as
  above, and the TypeScript CLI is removed.
- The user MUST build the handler artifacts for Go and Python before `apply` (a binary zip, a Python zip); the
  CLI hashes, checks and uploads them. A TypeScript handler is bundled as it is today (see below).

## Architecture

```
setup.ts ──┐ tree-sitter (pure Go) ─> syntax tree ─> language front end ─┐
setup.py ──┤  TypeScript, Python and Go grammars       (names, imports,   │
setup.go ──┘                                            constants, uses)  v
                          one Go derivation (names, options, usage, env) ─> config message (buf-generated types)
                                                                                      │ canonical text emitter
handler artifacts: TypeScript bundled with Bun; Go and Python built by the user       v
                                                              cloudgear.prototxt ─> cloudgear (Go): plan ─> apply ─> state,
                                                                                    endpoints.json ─> drivers (AWS, GCP, Neon, DNS)
```

### What the Go binary reads and writes

It is not true that the Go binary reads only the prototxt. `plan()` is a pure function of the config and the
state, but the commands also use:

- the **state** (`.cloudgear/state.json`, or S3 with its lock) and, for DNS tokens, `process.env`;
- the **site directories** named by `site_dir`: `plan` and `apply` read them again (`withSiteChanges`,
  `readSiteFiles`), recompute `site_files_hash` and refuse to go on when it differs from the config's
  ("changed since the config was generated; re-run generate"); the file selection (`Bun.Glob` include and
  exclude) and the content-type table MUST be reproduced;
- the **build artifacts**: `apply` reads each function's file at `bundle.path` (and the `files/` directory of
  included files), recomputes the hash and compares it with `bundle.sha256`. For TypeScript `generate` builds
  them with `Bun.build` into `.cloudgear/build/`; the user does not;
- `apply` writes `.cloudgear/endpoints.json` and stores it beside the state, even after a failure or when
  nothing changed; `import` rewrites `cloudgear.prototxt` (`syncAttached` inserts `attached { }` blocks by
  matching the generated layout), so the Go binary writes the prototxt too, and the layout is a contract;
- the author tag (`git config user.name`, `$USER`), `--env`, `--tag`, `--region` (router option, flag, then
  `AWS_REGION` and `GOOGLE_CLOUD_REGION`), `NEON_API_KEY`, and the `CLOUDGEAR_*_DRIVER` switches that select fake
  drivers in tests.

### The prototxt is a dialect

The TypeScript CLI's `src/config/prototxt.ts` (removed; see git history) was a hand-written encoder and parser: strings are quoted as JSON strings and field
order follows the keys of the object. `decodeConfig` also validated (bucket names, the archive, handler and
architecture rules, secret references, attached-origin JSON consistency). So:

- The config proto lives at `proto/cloudgear/config/v1/config.proto` (package `cloudgear.config.v1`) under
  `buf lint` and `buf breaking`, so the contract has an owner; the Go types are generated from it with
  `buf generate` and the analyzer builds that message.
- The Go binary MUST write the prototxt with a canonical emitter of its own that walks the generated message in
  the order the TypeScript writes it and quotes strings the way `JSON.stringify` does; protobuf-go's
  `prototext.Marshal` deliberately varies its whitespace between builds and MUST NOT be used to write it. Reading
  MAY use `prototext.Unmarshal`, which accepts the TypeScript output (72 generated configs and an all-fields
  config parsed without error in the review of PR 110). Step 1 MUST add golden files that both writers produce.
- The Go reader MUST port `decodeConfig`'s validation, not only the parsing.
- Every generator MUST carry over the `attached` blocks of the existing file (`previousAttached`), or the next
  `apply` removes the attached origins from live distributions.
- The side effects of `generate` are kept or dropped on purpose, each named in the port plan: the `local.env`
  update and `--no-local-env`, the deletion of `<config>.env.json`, the warning for git-tracked env files and
  the missing-variable check with `--allow-missing-env`.

### The libraries

Each library has, per resource kind, a constructor that records the declaration and a client that acts at run
time. The TypeScript packages are all `private: true` workspace packages at version 0.3.1 whose `exports` point
at raw `.ts`; no package imports `src/` and there are no cycles, so they can be published without untangling
the CLI. What they contain, and what the Go (`polymorph/runtime`) and Python (`python/`) libraries have:

| Library | TypeScript | Go | Python |
| --- | --- | --- | --- |
| blob | declaration, validators and constants, client | client only | client only |
| secrets | declaration, client, path validators | client only | client only |
| events | declaration and client | none | none |
| cache | declaration and a location accessor (`CLOUDGEAR_CACHE_*`); no client | none | none |
| functions | router declaration, `createHandler` runtime, `router.fetch` (SigV4, `endpoints.json` reader with `CLOUDGEAR_ENDPOINTS` and `CLOUDGEAR_ENDPOINTS_FILE` overrides), cron and method constants the planner imports | none | none |
| dns | declaration, client, Route 53, Gandi and Vercel drivers, `wildcardCovers` | none | none |
| cdn | `Cert` and `CDN` declarations, `status`, `url`, `fetch` (reads `endpoints.json`) | none | none |
| registry, stream, database, instance, network | declaration | none | none |
| iam | `Policy` declaration and validators; no client | none | none |
| core | handler runtime (`authenticated`, `claim`, `guard`) | none | none |
| debug | support code | none | none |

The declaration half is not only constructors. The analyzer and `providers.ts` import constants and validators
from it (`BLOB_STORE_OPERATIONS`, `BLOB_STORE_WEB_SITE_DEFAULTS`, `CACHE_ENGINES`, `DNS_PROVIDERS`,
`assertCorsRules`, `normalizeBlobPath`, `parseSecretPath` and more). These constants are generated from
`proto/cloudgear/v1/*.proto` by `ts/scripts/gen-schema.ts`, so the Go and Python constants MUST be generated from
the same protos, not ported by hand; that gives the libraries a conformance source and puts `buf breaking` over
the shared values.

The port MUST give each library the same names and rules as the TypeScript (path and name validation,
`CLOUDGEAR_*` variables, memory drivers, error texts), and each MUST have a test that runs the TypeScript test
cases. What the existing Go and Python clients offer that is reusable is the drivers, validators and tests;
their entry point (`blob.Open(ctx, opener, handle)` with a generated `Location()`) changes with the declaration
half, and so do the module path and the Python package and import names.

The deploy-only code the CLI shares with the libraries today (`createDnsDriver` with the Gandi, Route 53 and Vercel
drivers, `wildcardCovers`, the cron conversion, the blob, CORS and site validators, the cache tables) MUST be
placed on purpose: runtime code in the library module, deploy-only code in the CLI module, and the CLI module
MAY import the library module for shared constants. Step 0 records which is which.

### The analyzer

The TypeScript analyzer reads literals and call graphs; it never runs the user's code, and that is a property
to keep ("reviewable, credential-free, deterministic"). The Go analyzer does the same for all three languages.

**What the TypeScript analyzer needs from the compiler.** It makes no use of `getTypeAtLocation`, call
signatures, return types or assignability, and it never type-checks or reports compile errors. It resolves
names. Across `src/analyze` the calls are: `getSymbol` 24, `getValueSymbol` 8, `getDeclarations` 30,
`getAliasedSymbol` 2, `findReferencesAsNodes` 2, `getExportedDeclarations` 2 and `getModuleSpecifierSourceFile`
2. The only real type calls are in `checkPathParams` (`getType`, `isAny`, `isUnknown`, `getApparentProperties`), a
handler's input type against the `{placeholders}` of its route path; `FunctionRouter.url` already has a typed
overload, so `tsc` rejects the same mistake, and the analyzer's error is a fallback for projects that do not run
`tsc`. The compiler also supplies, implicitly, member resolution (`getSymbol` on the name of `x.m`: `this.m`,
`obj.m`, `ns.m` and inherited members) and module resolution (`tsconfig` JSONC and `extends`, `paths`,
`baseUrl`, `node_modules`, workspace symlinks, package `exports`, `.js` to `.ts`).

**Why that is enough, and why it is not a proof.** The design avoids types on purpose: a store is keyed by the
variable declared with `new BlobStore(...)`, which MUST be assigned to a variable; a parameter typed as a store
is not followed; a store passed as a value is widened, with a warning. Library classes, decorators and
`grant` are identified by following the symbol's alias chain to the declaration and reading the package name of
its file, not by import text, so re-export wrappers and `import * as` have to work. The same rule MUST hold for
Python and Go (stores only as module-level variables, a store passed as a value widens it); no measurement
exists for them, and the doc relies on the rule, not on a TypeScript number.

**The measurement.** On 28 November 2026, a syntax-only resolver (about 200 lines of TypeScript on ts-morph's
parser, without the checker) was compared with the type-aware analyzer:

| Measure | Result |
| --- | --- |
| Fixture and example files | 316; 291 import `@cloudgear/*`, 17 use relative imports, 3 use a bare path through `baseUrl`, none re-exports, 2 alias an import, 2 use `import * as` |
| Top-level declarations of the project (imports and parameters excluded), syntax-only resolver against the analyzer | 788 declarations, 784 references; 4 differences, all bare imports (`server/api`) that need `baseUrl`; 0 differences once it is read |
| Accesses to members of classes declared in the corpus (`Class.m`, `new C().m`, `this.m`, a parameter typed as a class) | 30; all resolved identically; no class in the corpus uses `extends` |

What it did not measure, and the first spike of step 2 MUST measure before the claim is relied on: the identity
of library symbols (`new BlobStore`, `@policy`, `grant`, the central primitive, since the resolver skipped every
import binding), re-export chains, tsconfig `paths` and `extends` (the example's tsconfig has `paths`, which the
prototype did not implement), workspace packages and `node_modules`, member resolution beyond user classes
(inheritance, `this.repo.save`, object-literal members such as `handlers.get`), `export default <expression>`,
which the prototype did not handle and the analyzer does, and locals and parameters. The corpus is mostly
single-file test fixtures; the exposure that matters for real projects is `scanEnvUse` (`envuse.ts`), which
resolves every identifier across a handler's whole import graph, where an unresolved member silently drops an
environment variable. An identifier the Go resolver cannot resolve MUST be treated as unknown, never as absent.

**The step 2 spike measured them** (`cli/internal/analyze/tsfront`: a binder, a module resolver, a library-identity
and member typer, and a port of `scanEnvUse`). `scripts/oracle-binder.ts` (removed; its recording is in `tests/oracle-binder/`) recorded the type-aware analyzer's answers
for the 316 fixture and example files and for 21 more files in `tests/binder-fixtures/`, written for the cases the
first review found missing: `tsconfig` `extends` and `paths`, class inheritance and `super`, static calls, results of
unannotated factories, `Promise`, unions, arrays and their callbacks, default exports of functions, expressions and
classes, `export * as`, namespaces, TSX, `for (var ... in)`, destructuring assignment and type assertions, one
function per file so that top-level code does not hide differences. The whole recording loads, binds and resolves in
about 2 seconds, including the library packages it imports.

| What | Result |
| --- | --- |
| References of 817 top-level declarations (788 in the corpus); only 24 references cross files, so this row is mostly name resolution inside a file | 0 differences |
| 1,241 distinct calls and `new` expressions that resolve to a library export or a project declaration (1,207 of the recorded calls are to `@cloudgear` libraries) | 1,240 identical, none extra |
| 561 property accesses (methods, fields, namespace members, `this.x`, `super.x`, accessors, object-literal members) | 558 identical, none extra |
| Environment variables reached by 329 top-level functions, and by every function with a body (407: methods, handlers, nested functions; 67 reach a variable, 88 distinct variables, 6 span more than one file) | 0 differences |

The four misses are pinned by the tests so that they cannot change unnoticed. `(await loaders[key]!()).default`
over a `Record<string, () => Promise<{ default: ... }>>` needs a generic type evaluated, and `context.auth?.subject`
in `@guard(async (_input, context) => ...)` types `context` by the signature of a library function (contextual
typing). Neither is rare in real projects, so "no type inference" is true only of the shapes below.

What the member typing needed: a variable's initializer or annotation; a parameter, field or constructor parameter
property; `this`, `super` and static access; an object literal; an inline object type, a type alias or a
`ns.Type` reference; a method whose return type says `this` or names a class; a function's return type read from
its annotation or from agreeing `return` statements, with `Promise<T>` (and `async`), `T[]`, `T | undefined`, `await`,
indexing and `map`/`forEach`/`filter`/`find`/`some`/`every` callbacks. Overloads in a class body are method
declarations to the checker. Findings that cost time, which the real front end MUST keep: `tsconfig` is JSON with
comments, and a naive comment stripper breaks on `"server/*"` in `paths`; tree-sitter parses `await a.b<T>(x)` as a
call of an await, so the call starts at `await` and the checker's starts at `a`; a tagged template is a
`call_expression` in tree-sitter and not a call to the checker; `declare function` is a `function_signature`; an
argument's parent is `arguments`; decorators in a class body are siblings before the method, and ts-morph starts a
method at its decorator; `export default function` starts at `export`, `export default () =>` at the arrow;
`extends Base`, `implements` and `typeof x` identifiers are not value references but the checker follows them, so
the environment scan MUST resolve them by name; a namespace is wrapped in an `expression_statement`; `<T>x` and
parenthesized comments shift the first named child; `.tsx` needs the TSX grammar.

Not covered by an oracle, so only unit-tested or unproven: the shapes of package `exports` (string, array with
fallbacks, conditions at the top level, `*` patterns, condition order), multiple and package `extends`, a relative
directory with `package.json` `main`; and these, which are not handled at all: element-access and `super()`
callees, `import x = require()`, `export =`, `package.json` `imports`, `.mts`/`.cts`, inheritance through
generics, and any contextual typing. The environment scan returns an `Unresolved` list: an identifier with no declaration, no runtime or DOM global
and no ambient `declare` in the project's `.d.ts` files; an import, `require` or `import()` of project code (a
relative path, a `package.json` `imports` alias, or one a `tsconfig` maps) that does not resolve, is not a known data
file, or has a computed specifier; a call through a computed member (`x[k]()`); and a method call on a receiver whose
type is unknown where the reached project code declares a method, a function-valued field or an object-literal
function of that name. Over the corpus it flags 3 of 407 functions: two imports of files that do not exist and a
computed `import()`. Unit tests cover each kind and the cases that must stay quiet. It still says nothing about a
call through a callback or parameter (the callback's body is scanned where it is written), property access on an
`any` value, `import z = N.y`, and an implementation that nothing the function reaches imports (the type checker
cannot see those either). `generate` MUST warn when the list is not empty, which
the port of `generate` will do. The
size is about 2,300 lines of Go for all of it (the estimate for the binder with module resolution alone was 800 to
1,200; the environment scan is about 550 lines of it).

**What the analyzer is.**

- **A front end per language,** over tree-sitter trees: a binder with module resolution (TypeScript:
  relative paths, `tsconfig` JSONC and `extends`, `baseUrl` and `paths`, package `exports` and `imports`,
  `node_modules` and workspace packages, which are analyzed as application code, `.js` to `.ts` mapping and
  index files; Python: package paths, `__init__` and relative imports; Go: import paths, the module path and
  the package scope that spans every file of a directory), constant folding (same-file `const` only, for parity:
  the TypeScript analyzer does not fold imported constants, so any case Go accepts and TypeScript rejects MUST be
  listed with the oracle exceptions), `process.env.X`, `os.environ` and `os.Getenv` resolved from the shell and
  `--env-file` with the TypeScript rules, initializer chasing, and recognition of the library's constructors
  through the alias chain. A tree with ERROR or MISSING nodes MUST be rejected with its position, because
  tree-sitter's error recovery differs from TypeScript's. A front end rejects what it cannot know, with a
  position, as the TypeScript analyzer does.
- **A shared model and one derivation in Go,** a port of what `generate.ts`, `providers.ts`, `names.ts` and
  `routes.ts` derive (about 900 lines of TypeScript): physical names and clash checks, option serialization and
  validation, certificate usage, the API domain, the variables that name a resource, secret bindings, schedules,
  event triggers. There is one implementation for all three languages and TypeScript's is retired with the
  TypeScript CLI.
- **Permissions** are inferred from the references to each declared store, in all three languages, by the
  rules of the TypeScript analyzer (direct operations; `client()` and a store passed as a value widen it, with a
  warning, unless `grant(store, ...)` narrows it; `@policy` and `grant` equivalents for Python and Go). They are
  checked against the plan by the Go binary.
- **`checkPathParams`** is not ported at first; a best-effort version (an inline object type, or a type alias in
  the same file) MAY come later.
- **`dry`** cannot come from a comment in Go or Python: it is an explicit option (`Resource.dry` exists), and
  the TypeScript directive keeps working.
- **Project name.** `generate` takes `--project`, else the `package.json` name, else the directory name, and
  sanitizes it; the name prefixes every physical name, so it is a state-compatibility item. A Go or Python
  project has no `package.json`: the rule is the `pyproject.toml` name for Python (decided), the last element of
  the `go.mod` module path for Go (the proposal, not yet confirmed), else the directory; it MUST reproduce the
  names of any project that already has state.

**Tree-sitter's cost.** The `cgofree` modules (runtime v0.1.0 on tree-sitter 0.27.0; grammars TypeScript 0.23.2,
Python 0.25.0, Go 0.25.0, tagged October 2026, MIT licensed, Go 1.26) are the C runtime compiled to WebAssembly
and translated to Go by `wasm2go` (about 5 MB of generated Go, an embedded blob, `unsafe`); the project's
changelog reports identical results to a native build on 30,277 inputs. They build with `CGO_ENABLED=0` (a spike
produced a 5.5 MB binary that parsed equivalent setups in all three languages in about 3 ms). The TypeScript
grammar is imported as `github.com/cgofree/tree-sitter-typescript/typescript` (and `/tsx`). A spike found
no ERROR nodes for decorators, `satisfies`, enums, template literals, `import x = require`, Python decorators,
keyword arguments and f-strings, and Go composite literals, keyed elements and generics, and these gaps:
`export type * from` and `import defer * as ns` (TypeScript), type-parameter defaults (Python), and generic calls
in Go (`Map[string, int](nil)` parses as `type_conversion_expression` over `generic_type`, so a Go front end MUST
treat that shape as a call). The oracle MUST include a grammar-conformance set per language. The maintenance risk
is real (one organization, seven weeks old, generated code no one reviews by hand): the dependency MUST be
vendored or have a tested upgrade path before the analyzer ships.

`microsoft/typescript-go` is not an option: TypeScript 7's native port is complete, but its parser and checker
are `internal/` packages that Go refuses to import, its README marks the API "not ready", and its repository is
closed in favor of `microsoft/TypeScript`.

### The resource graph and cost layer

Every front end records the store calls of a function in `Function.Calls`, a list of `StoreCall` sorted by kind,
resource and operation. A `StoreCall` has the kind (`blob`, `secret` or `table`), the resource name, the
operation, `Count` (call sites) and `InLoop` (sites that repeat) with their positions in `LoopSites`, ordered by
file, line and column. Operations use the TypeScript method names in every language: `get`, `getText`,
`getJson`, `exists`, `put`, `delete`, `list`; a secret read is `get`. A call that the analyzer cannot attribute
to a store MUST NOT be counted.

A site repeats when it is under a loop in its own function, when its function is called from a loop, or when
its function is on a call cycle (recursion, Go `goto` back to an earlier label). A loop's iterable (TypeScript
`for...of`, Go `range`, the first Python iterable) and a `for` initializer run once. The front ends recognize:

- TypeScript: `for`, `for...of`, `for...in`, `while`, `do`, and callbacks given to `forEach`, `map`, `filter`,
  `flatMap`, `reduce`, `reduceRight`, `some`, `every`, `find`, `findIndex`, `findLast`, `findLastIndex`, `sort`,
  `toSorted` and the second argument of `Array.from`.
- Go: `for` and `range`, and a backward `goto`. A function literal bound to a variable is followed when called.
- Python: `for`, `while`, comprehensions and generator expressions, and callables given to `map`, `filter`,
  `reduce`, `starmap`, `takewhile`, `dropwhile`, `filterfalse` or as `key=` of `sorted`, `min`, `max`, `sort`.
  A nested `def` is followed when called by name.

`cloudgear generate` prints one notice per repeating site, for example
`setup.go:32:10: "app": secret "/crosslang/loops/RETRY_TOKEN" get runs inside a loop`. A store passed as a value
or through `client()` adds the notice `calls made through it are not counted`. Notices go to stderr and never fail a
build. The TypeScript oracle comparison drops them; the `notices:` section of the crosslang `expected.report`
goldens records them for Go and Python.

`cloudgear generate` writes the counts to `cloudgear.graph.json` beside the config, and `cloudgear cost` prices them
(see [cost.md](cost.md)).

Limits. Counts are static call sites, not run-time counts, and no iteration count is estimated. A
TypeScript count is per handler, because each handler is a function; a Go or Python count is per artifact,
because the whole artifact is one function. A callee reached from both a loop and a straight-line caller is
flagged for all of its sites. The analyzer follows `const alias = store` in TypeScript but not a store passed as
a parameter. Cache, mailer and bus calls are not counted, and tables are tracked only by the TypeScript front
end.

Known limits, none of them diagnosed:

- Go and Python do not count a call through a method value (`get := data.Get`).
- A callback that no loop in its own function reaches is not seen as repeating: Go `sort.Slice` or a helper
  that loops, Python `f = lambda ...` or `functools.partial`, TypeScript `setInterval`.
- A TypeScript closure that is only referenced in a loop, or a `let` variable assigned several closures, is
  flagged as repeating.

`cloudgear generate` also writes the resource graph as `cloudgear.graph.svg` next to the config (`--config`
moves both). Columns run left to right: the API and CDNs, then routes, schedules and bus events, then functions,
then stores, secrets, tables, buses, caches and mailers. An edge from a function joins its calls on one resource,
one line per operation with its `Count`, plus how many of those sites repeat. Edge styles, from weakest to
strongest when one edge has several:

- thin blue: an API or CDN serving, or a route, schedule or bus event invoking a function;
- solid: every call is counted and none repeats;
- dotted gray: not every call is counted. This covers a store passed as a value or granted, whose line lists
  its path and accesses (prefixed `not counted:` when other calls on that resource are counted), secrets bound
  through `env`, bus publishes, cache and mailer use, and tables the front end does not track;
- dashed orange: at least one site repeats.

Rows follow the order of what a node connects to, so a function's stores sit beside it. The file is rewritten
on every run and is deterministic for a given setup. Labels over 30 characters are shortened; the full name is
the node's tooltip.

### The Go front end

`internal/analyze/gofront` parses a Go setup and the project packages it imports with `go/parser`; it never
type-checks and never runs the code. `analyze.Go` turns what it reads into the shared model, so the derivation in
`generate` is the one the TypeScript front end uses. A syntax error is reported as `file:line:col: message`, and a
construct that cannot be folded is rejected with its position, as in the TypeScript front end. Constructs the front
end does not read return the existing `Unsupported` error.

**Declaration shape.** The setup is the application's own Go program (`package main`, usually with
`lambda.Start(rt.LambdaHandler())`). The front end reads these forms, and a Python front end SHOULD mirror them
with its own idioms:

- `var rt, err = functions.New("aws", options...)` at package level, exactly one per app. `functions.New`,
  `blob.New` and `secrets.New` MUST each be the only value of a package-level `var` whose first name is not `_`;
  any other place is rejected with its position.
- `functions.WithArtifact(path string, options...)` as a router option names the zip the user built from the
  program. The path MUST be a string literal or a constant of the same file; it is relative to the directory of
  the setup file unless absolute. `functions.WithArchitecture("x86_64" | "arm64")` and `functions.WithFunctionName(name)`
  are its options. The function is deployed through the foreign-zip path: runtime `provided.al2023`, handler
  `bootstrap`, the zip copied to `build/<name>/function.zip` and hashed with SHA-256. The architecture is written
  to the config only when given; without it Lambda's default, x86_64, applies. The name defaults to the zip's file
  name without its extension. Every route of the router belongs to that one function. A missing file stops
  `generate` with an error that names the path; a file that is not a zip does too.
- `rt.URL(method, path, handler, options...)` with the route options `WithName`, `Public`, `WithRequest`,
  `WithSchedule(cron, map[string]string{...})` and `OnEvent(type)` (the default bus). Method, path, names and
  cron expressions MUST fold to strings: literals, constants of the same file, `+` over those, and `net/http`
  `MethodX`. The default route name is `<METHOD> <path>`, as in the runtime. The handler MUST be a function
  literal, a package-level function (also of another project package) or a method whose receiver type is
  visible.
- `blob.New(provider, uri, blob.WithPath(...), blob.WithRegion(...))` and `secrets.New(provider,
  secrets.WithService(...), secrets.WithRegion(...), secrets.WithKMSKey(...))`. A secret is read with
  `p, err := store.Path("/literal")` followed by `p.Get(ctx, "NAME")`; the binding names the secret and sets no
  environment variable, because a Go function reads its secrets itself (`Path.Env` is declined).
- Runtime-only router options (`WithMode`, `WithEndpoints`, `WithEndpointsFile`, `WithAuthentication`,
  `WithCredentials`, `WithRegion`, `WithTokenHeader`, `WithHTTPClient`) are ignored. `WithAuthenticator` and
  `WithRateLimit` are declined: until a runtime that verifies tokens exists, a router that authenticates MUST be
  refused for a function that is not TypeScript. The router's `authenticated` setting is `iam`.
- Provider `azure` is declined with a message that names the provider. `Router.Foreign` is declined: declare the zip
  with `WithArtifact`.
- Provider `gcp` deploys the zip as a Cloud Functions (2nd gen) source deployment, not a binary: the zip MUST be a
  source zip with `go.mod` at its top level (your packages beside it), which Cloud Functions builds with its Go
  buildpack, and the program MUST register `functions.HTTP("<entry point>", rt.GcpHandler())` from the Functions
  Framework. `functions.WithRuntime("go127")` sets the runtime and `functions.WithEntryPoint("name")` the registered
  name; they MUST be string literals or constants of the same file and apply to provider `gcp` only. The runtime MUST be
  `go126` or `go127` (default `go127`), the Cloud Functions runtimes that are generally available on 2026-12-12 and
  not yet deprecated; the entry point MUST match `^[A-Za-z_][A-Za-z0-9_]{0,127}$` (default `handler`).
  `WithArchitecture` is refused, and so is `generate --build`, which builds a Lambda `bootstrap` binary: the user
  MUST build the source zip. The config gets a `@gcp.CloudFunction` function with `runtime: "go127"`,
  `handler: "<entry point>"` and a bundle with `archive: true` and the zip's SHA-256; the CLI uploads the zip as it is
  and the driver sets `buildConfig.runtime` and `buildConfig.entryPoint` from them, validating both again. Schedules,
  events, `include`, secret stores and per-route artifacts are refused on gcp: every route belongs to the one function
  the zip holds, as on aws. The analyzer MUST NOT produce an `api` block for gcp (a router `Cert` is refused on gcp);
  a hand-written `api { provider: "gcp" }` block makes the planner want a `@gcp.ApiGateway` entry that depends on the
  routed functions, refreshed when they change, and refuses a CDN, method routing, attached origins, a region API
  Gateway lacks and a function that is not a Cloud Function. Its outputs are `api_id`, `gateway_id`, `config_id`,
  `project`, `region`, `hostname`, `url`, `service_account`, `service_account_created` and `invoker_functions`; `apply`
  prints `url` and `endpoints.json` lists it as `api`. See [clouds.md](clouds.md).

**Binding.** Imports resolve through the `go.mod` module path (project packages), the path of the library module
(`github.com/elaous/cloudgear/go/...`) and the local alias of each file, across all files of a package. A dot
import is declined. The project name is the last element of the `go.mod` module path, without a `/vN` suffix.
Constants fold from the same file only, as in the TypeScript analyzer.

**Usage and environment scan.** From the handlers and from every loaded package's `init` functions and package-level
initializers (blank imports included), the scan walks the call graph through project packages. Store methods give the accesses (`Get`, `GetText`, `GetJSON`: read;
`Exists`: read and list; `Put`, `PutText`, `PutJSON`: write; `Delete`; `List`). A store used as a value or through
`ProviderClient` is granted every operation, with a warning that names the position. `os.Getenv("X")` reads a
required variable, `os.LookupEnv("X")` and `syscall.Getenv("X")` an optional one; `os.Environ`, `os.ExpandEnv`,
`os.Expand`, `syscall.Environ` and any read whose name does not fold are reported as dynamic. These are reported
as unresolved, never as absent: an identifier with no declaration, a call through a function value or a
function-typed struct field, a method call or method value whose receiver type is not visible where a project method
of that name exists, and a call into a package outside the project that is not a library package or a standard
package known to read no environment (`fmt`, `strings`, `errors`, `context`, `time`, `sort`, `strconv`, `net/http`,
`io`, `bytes`, `math`, `regexp`, `sync`, `log`, `encoding/*`, `crypto/*` and a few more). A method value whose
receiver type is visible is followed.

**Confinement.** The front end reads only files under the project root (the working directory). A `go.mod` search
stops at the root, an import path with a `.` or `..` element is rejected, a symbolic link that leaves the root is an
error, a source file over 2 MB is refused, and an internal panic is reported as an error. `WithArtifact` MUST name a
file inside the root (a path that leaves it, by `..`, an absolute path or a link, is rejected). The setup package MUST
be `package main`. The build constraints use the declared architecture (amd64 by default) with `GOOS=linux` and the
`lambda.norpc` tag. The zip MUST hold an executable `bootstrap` entry and MUST NOT be empty; a zip over 250 MB is refused.

**Known limits.**

- Threat model: analysing an untrusted project is safe, because the front end only parses files under the root and
  never runs them. Every read and write that the CLI itself makes (`go.mod` and `go.sum`, every `.go` file through the
  `go/build.Context` hooks, the artifact zip in `generate`, and the zip that `--build` writes through a temporary file
  and a rename) goes through one `os.Root` opened on the project root (`internal/confine`), so a link swapped in
  between a check and the read is refused by the operating system and not followed outside the root.
- `go.mod` is parsed with `golang.org/x/mod/modfile`; a file that does not parse is an error. A local-path `replace`
  whose target is outside the root, does not exist, or holds (or whose `vendor/` holds) a symbolic link that is
  absolute, dangling or leaves the root, is an error naming the link, for analysis and for `--build`. The module
  directory and the build directory are resolved physically first (every link resolved), and `--build` runs `go build` there with `PWD` set to
  it, because the go command resolves relative `replace` targets from its physical working directory. The parser is
  `golang.org/x/mod` v0.43.0, which reads the `ignore`, `tool`, `godebug` and `toolchain` directives. A `vendor`
  directory is allowed and is not used by `--build`, which runs with `-mod=readonly`.
- `--build` runs `go build` with `-modfile` set to a private copy of the `go.mod` and `go.sum` that the front end
  verified, so a `go.mod` swapped on disk after the check is not read (`TestBuildIgnoresAGoModSwappedAfterTheCheck`).
- `//go:embed` cannot reach outside the project: `go build` rejects a `..` or absolute pattern, a linked file and a
  linked directory (`TestGoEmbedCannotReachOutsideTheProject` runs the real toolchain on each), so the analyzer needs no
  check of its own.
- Only the `go build` subprocess that reads the tree cannot be confined from the CLI's own process: after the checks it
  opens the module files, sources and replace targets itself, and a local attacker who swaps one of them in that window,
  or creates a replace target or a link in its tree after the check, is out of scope. `--build` MUST only be run on projects the user trusts.
- The architecture is read first, from every file of the setup directory whatever its build constraints (the literal
  or same-file constant argument of `functions.WithArchitecture`), and the packages are then loaded with that
  `GOARCH`; declaring the architecture in two places is an error.
- Calls into packages outside the project are not followed; they are reported as unresolved unless the package is a
  library package or a standard package known to read no environment. Environment-reading calls such as
  `os.UserHomeDir`, `os.TempDir`, `http.ProxyFromEnvironment`, `time.LoadLocation` and `x509.SystemCertPool` are
  reported as dynamic reads.
- `go` ignores an empty environment value and falls back to the `go env -w` file, so the build sets `GOENV=off` as
  well as clearing `GOFLAGS`. `GOPROXY`, `GOPRIVATE`, `GONOPROXY`, `GONOSUMDB`, `GOSUMDB` and `GOINSECURE` are read
  from the process environment only: values set with `go env -w` are ignored by `--build`, so a project that needs
  them MUST set them in the environment.
- A symbolic link with an absolute target is refused even when it points inside the root, by `within` and by the
  confined reads alike, and the error names the link; use a relative link.
- Windows is not tested: `os.Root` link handling, `PWD` and the path checks have only been run on Linux.

**Building.** The user MUST build the artifact before `apply`. `generate --build` is off by default; when given it
runs `GOOS=linux GOARCH=<arch> CGO_ENABLED=0 GOENV=off GOFLAGS= GOWORK=off GOTOOLCHAIN=local GOAMD64= GOARM64= go build
-mod=readonly -modfile=<private copy of the verified go.mod> -buildvcs=false -tags lambda.norpc -trimpath -o bootstrap .` in the setup's directory and writes a zip that holds only
`bootstrap`, with a fixed timestamp and mode 0755, to the declared path, which MUST be inside that directory; it writes
a temporary file and renames it, and refuses a symbolic link as the target (`internal/gobuild`). The zip bytes depend on
the Go toolchain version, so a hash recorded with one version MAY differ under another.

### The Python front end

`internal/analyze/pyfront` parses a Python setup and the project modules it imports with tree-sitter-python; it never
imports, executes or type-checks the code, and needs no Python interpreter. `analyze.Python` turns what it reads into
the shared model through the same derivation as the Go front end (`internal/analyze/foreignmodel.go`), so permissions,
secrets, schedules and events are derived once for both. A syntax error is reported as `file:line:col: message` from the
first tree-sitter ERROR or MISSING node (or an empty block), and a construct that cannot be folded is rejected with its
position. Constructs the front end does not read return the existing `Unsupported` error.

**Declaration shape.** The setup is the application's own Python module (`setup.py` by default, whatever file is
passed to `generate`), usually ending in `handler = router.lambda_handler()`. The front end reads these forms:

- `router = Router(provider, ...)` or `router = functions.Router(provider, ...)` at module level, exactly one per app.
  `Router`, `BlobStore` and `SecretStore` MUST each be the whole right side of a single-target assignment at module
  level, to a name bound nowhere else in that module; any other call or reference to them (in a function, as a value,
  as a base class) is rejected with its position. They resolve through `from cloudgear import ...`,
  `from cloudgear.functions import Router`, `import cloudgear.functions as f` and the like; the modules `cloudgear` and
  `cloudgear.*` are always the library, even when a directory of that name sits beside the setup file.
- The router options `artifact`, `architecture`, `function_name`, `runtime` and `handler` describe the zip the user
  built from the program. `artifact` is a string literal or a module constant of the same file, relative to the
  directory of the file that holds the call unless absolute, and MUST resolve inside the project root. It is the only
  function behind every route of the router. `architecture` is `"x86_64"` or `"arm64"` and is written to the config only
  when given (Lambda's default is x86_64, as for Go). `function_name` defaults to the zip's file name without its
  extension. `runtime` is one of `python3.11` to `python3.15` and defaults to `python3.13`. `handler` is
  `module.function` and defaults to `<setup file name without .py>.handler`, so `handler = router.lambda_handler()` in
  `setup.py` is `setup.handler`. The function is deployed through the foreign-zip path: the zip is copied to
  `build/<name>/function.zip` and hashed with SHA-256. `architecture`, `function_name`, `runtime` and `handler` without
  `artifact` are errors.
- `@router.url(method, path, ...)` as a decorator of a `def` or `async def`, and `router.url(method, path, handler,
  ...)` as a call (also with keywords `method=`, `path=`, `handler=`). The options are `name`, `public`, `request`,
  `schedule` and `on`; any other keyword is `Unsupported`. Method, path, name, cron and event types MUST fold to strings:
  literals, implicit concatenation, `+` over those, and a module constant assigned exactly once at module level in the
  same file (a name that is also assigned in a function with `global`, in a loop, or twice does not fold). `public` and
  `request` MUST be `True` or `False`. `schedule` is `"cron"`, `("cron", {"k": "v"})` or a list of those; `on` is a string
  or a list or tuple of strings. As in the runtime, the default route name is the handler's `__name__` (the `def` name),
  and `<METHOD> <path>` for a lambda; a handler with other decorators, or one whose `def` the front end cannot see, MUST
  be named with `name=`. The handler MUST be a decorated `def`, a lambda, a function or a bound method declared in the
  project.
- `BlobStore(provider, uri, path=..., region=...)` and `SecretStore(provider, service=..., region=..., kms_key=...)`.
  A secret is read with `p = store.path("/literal")` followed by `p.get("NAME")`; the binding names the secret and
  sets no environment variable, because a Python function reads its secrets itself (`path.env(...)` is declined). The
  `driver=` option is declined.
- Runtime-only router options (`mode`, `endpoints`, `endpoints_file`, `authentication`, `credentials`, `region`,
  `token_header`, `timeout`) are ignored. `authenticate` and `rate_limit` are declined, as for Go: a router that
  authenticates MUST be refused for a function that is not TypeScript. `cert_domain` and unknown options are declined.
  The router's `authenticated` setting is `iam`.
- Provider `azure` is declined with a message that names the provider. `Router.foreign` is declined: declare the zip
  with `artifact`.
- Provider `gcp` deploys `artifact` as a Cloud Functions (2nd gen) source deployment: the zip MUST be a source zip with
  `main.py` at its top level (and `requirements.txt` for dependencies, which Cloud Functions installs). `runtime` keeps
  the form `python3.11` to `python3.15` (default `python3.13`) and is written to the config as `python311` to
  `python315`, the runtimes that are generally available on 2026-12-12. `handler` is the entry point, a function name in
  `main.py` matching `^[A-Za-z_][A-Za-z0-9_]{0,127}$` (default `handler`). The entry point lives in the zip's `main.py`, not in the setup file, so the front end does not read
  it from the setup file; only when the setup file is itself named `main.py` and does not bind the default
  `handler`, it warns. `architecture` is refused. The
  rest is as for Go on gcp: a `@gcp.CloudFunction` function with `handler` and an archive bundle, schedules, events,
  secret stores and per-route artifacts refused.
- Star imports, `__import__`, `exec`, `eval`, `compile`, `importlib.import_module`, `importlib.util`, `runpy`, `imp` and
  `pkgutil.iter_modules` are declined, because they load or run code the front end cannot see.

**Binding.** Absolute imports resolve inside the directory of the setup file (it plays the part of `sys.path[0]`), in
Python's order: a package with `__init__.py`, then a module, then a directory without `__init__.py` as a namespace
package. Every parent package of an imported module is loaded, so its import-time code is scanned. Relative imports
count from the importing module's package; one that would leave the top-level package, including from the setup file,
is an error. Import names are plain ASCII identifiers; any other import name is external. `import a.b as x`,
`from a import b as c`, and re-exports through `__init__.py` are followed. Imports inside functions and `if` blocks are
loaded and bound where they are written. Names are resolved with Python's scoping rules (parameters, assignments, loop
and `with` targets, `global`, class scopes), so a local named `os` is not the module. A module named like a standard
library module that sits beside the setup file shadows it, as in Python.

**Usage and environment scan.** From the handlers and from the import-time code of every loaded module (module-level
statements, class bodies, decorators and default values, but not function bodies until a function is referenced), the
scan walks the call graph through project modules. Store methods give the accesses (`get`, `get_text`, `get_json`:
read; `exists`: read and list; `put`: write; `delete`; `list`). A store used as a value or through `client()` is granted
every operation, with a warning that names the position. `os.environ["X"]` reads a required variable;
`os.environ.get("X")`, `os.getenv("X")`, `os.environ.setdefault`, `os.environ.pop("X", default)` and `"X" in os.environ`
read an optional one (`os.environ.pop("X")` without a default is required). Writes and deletes do not count as reads.
`os.environ` used as a value, `.copy()`, `.items()`, `.keys()`, `.values()`, `.popitem()`, `os.environb`, any read whose
name does not fold, and calls that read the environment implicitly (`os.path.expanduser`, `os.path.expandvars`,
`tempfile.*`, `pathlib.Path.home`, `shutil.which`) or hand it to a child process (`subprocess.*`, `os.system`, `os.popen`,
`os.exec*`) are reported as dynamic. These are reported as unresolved, never as absent: a call of a name with no
declaration, of a parameter or other value that is not a nested function or lambda, `getattr`, `setattr`, `vars`,
`globals`, `locals` and `dir`, a method call whose receiver class is not visible where a project class declares a method
of that name, a call of an attribute that is not a method of a visible class, and a call into a module outside the
project that is not a library module or a standard module known to read no environment (`json`, `re`, `os.path`,
`logging`, `datetime`, `typing`, `dataclasses`, `collections`, `hashlib`, `base64`, `urllib.parse` and a few more).
Constructing a project class follows `__init__`, `__new__` and `__post_init__`, and a method whose receiver is `self`,
a variable assigned from a class call, or a parameter annotated with a project class is followed, through project base
classes. A method value whose receiver class is visible is followed.

**Confinement.** The front end reads only files under the project root (the working directory), through one `os.Root`
(`internal/confine`) as for Go, so a link swapped in between a check and the read is refused by the operating system.
A symbolic link that leaves the root is an error, also when a module probe meets it; a link with an absolute target is
refused even when it points inside the root; a source file over 2 MB is refused, as are a source with a null byte, a
setup that reaches more than 256 modules or 32 MB of source, a tree with more than a million syntax nodes or nesting
deeper than 400 levels, and more than 5000 routes. The analyzer recovers from an internal panic and reports it as an
error. `artifact` MUST name a file inside the root (a path that leaves it, by `..`, an absolute path or a link, is
rejected). The zip MUST NOT be empty, MUST hold the handler's module at its top level (`module.py` or
`module/__init__.py`, with dots as directories) as a regular file, MUST NOT hold an entry whose name is absolute or
contains `..`, and MUST NOT be over 250 MB unzipped; the same checks (apart from the entry) apply to a Go zip. The
project name is `[project].name` of the `pyproject.toml` found from the setup file's directory up to the root; it is read
with a strict reader of the TOML subset it needs, and a file the reader does not understand, a name given twice and a
name that is not a valid distribution name are errors.

**Known limits.**

- Threat model: analysing an untrusted project is safe, because the front end only parses files under the root and
  never runs them. A module is read from the filesystem only when an import statement reaches it; code that loads
  files by other means (`open`, `exec`, plugin directories) is not followed.
- A bare `os`, `sys`, `builtins` or `posix` used as a value (an alias, an argument, `sys.modules`, `builtins.getattr`,
  `operator.attrgetter`), any route to them through another module (`os.path.os`, `os.sys`, `subprocess.os`,
  `posixpath.os`), `os.path` used beyond its known-safe members, and `inspect.getmodule` or `gc.get_objects` are reported
  as dynamic or unresolved reads. `__dict__`, `__globals__`, `__builtins__`, `__closure__`, `__code__`, `__loader__` and
  `__spec__` on any object are reported as dynamic reads; `os.__name__` and `sys.__stdout__` are not. A name bound more
  than once where one binding is an import of `os`, `posix`, `nt`, `sys` or `builtins` is reported as an ambiguous name
  unless the other bindings are the same import or a plain literal such as `None`.
- Annotations are scanned, because Python 3.10 to 3.13 evaluates them; naming a class in an annotation does not run
  its constructor. A string annotation, including a forward reference inside `list["X"]` or `X | "Y"`, is parsed as an
  expression and scanned like any other annotation, and so is every annotation in a file with
  `from __future__ import annotations`. The strings inside `Literal[...]` and the extras of `Annotated[...]` are not
  parsed as annotations, but their other parts are still scanned. A string annotation that is not one plain single-line literal expression (it has an escape, an f-string, a concatenation or a
  syntax error) is reported as an unresolved read when it names `environ`, `getenv` or `putenv`.
- The special methods `__enter__`, `__exit__`, `__str__`, `__del__`, `__getitem__`, `__call__` and the like are read
  when a class is constructed, and a module-level `__getattr__` is read whenever its module is loaded.
- A setup is read within 2,000,000 syntax nodes across all modules and 30 seconds of parsing; string annotations parsed during
  the scan count against both. The deadline does not cover scope resolution or the rest of the scan, which are bounded by
  the node limit only. A source file MUST be valid UTF-8,
  and the setup file, every module and `pyproject.toml` MUST be regular files.
- Windows is not tested: `os.Root` link handling and the path checks have only been run on Linux.
- Only the entry directory is searched for project modules. A `src/` layout, a `sys.path` change, an editable install
  and a `.pth` file are not read, and the imported name is then external and reported as unresolved when called.
- Conditional code is read as if every branch ran, and unreachable `def` bodies are read only when referenced.
- Type information is limited to what is written: `self`, a variable assigned from a class call, and an annotation
  that names a project class. Anything else is reported as unresolved when a project method of that name exists.
- Environment reads through `sys.modules`, `ctypes` or a C extension are not seen.
- A module constant folds only from the same file, assigned once at module level.
- `generate --build` does not build Python: the user MUST build the zip, for example `pip install -t build/package -r
  requirements.txt`, then zip `build/package` together with the application code, and the handler module MUST be at
  the top level of the zip. `generate` refuses `--build` for a Python setup. The CLI never runs `pip`, `python` or any
  user code, so a Python setup needs no Python toolchain to analyze; the build of the zip is trusted to the user.
- A route name that depends on the runtime's `__name__` is derived only for a decorated or named `def`.

### The settings a function bakes in

`bundleFunction` writes an `entry.ts` that compiles the route table, `trustContext`, the JWT settings,
`request` and `response` modes and the secret bindings into a TypeScript function, and bundles it with
`Bun.build`. The recipe is `Bun.build({ entrypoints: [entry], outdir, naming: "index.mjs", target: "node",
format: "esm", minify: true })` on an `entry.ts` whose imports are absolute paths from
`Bun.resolveSync(adapter, dirname(source))` (package `exports` resolution from the user's project). With a Go
analyzer the Go binary knows all the settings; what it cannot do without Bun is bundle. So for TypeScript
`cloudgear generate` MUST write the `entry.ts` and MAY run Bun as a subprocess (Bun is a requirement for
TypeScript projects only), and the hash contract moves only if `entry.ts` is not byte-identical: the settings in
it are `JSON.stringify` output (routes, JWT settings, secret bindings) in insertion order, so the Go writer MUST
reproduce `JSON.stringify` byte for byte (no HTML escaping, keys in the order the TypeScript writes them), and the
Bun command line and the JavaScript API are not known to give the same hash, which step 0 MUST check. Go would
otherwise have to implement package `exports` resolution itself or ask Bun to resolve. The bundle's hash, the
`.cloudgear/build/` layout and the rest stay as they are. A Go or
Python function has no such wrapper, so how these settings reach it (environment variables or a config field the
runtime reads) MUST be decided before any non-TypeScript function is deployed, and the Go and Python functions
runtimes (about 2,000 lines each, ported from `ts/packages/functions` and `ts/packages/core`) MUST land before or with
it. Until a runtime that verifies tokens exists, a function that is not TypeScript MUST be refused on a router
with `jwtAuth` or `authenticated: none`, because it has a public Function URL. Go and Python functions on GCP
are supported by the runtimes: `Router.GcpHandler` (Go, for the Functions Framework) and `Router.gcp_handler` (Python, for a
Flask request) normalize a Cloud Functions HTTP request like the TypeScript `createHandler` in `drivers/gcp.ts`, never trust
the forwarded context, and answer the invoke protocol. The CLI deploys them from a user-built source zip through the
GCP driver's source upload (see "The Go front end" and "The Python front end"); one function serves every route, so
per-route artifacts on GCP stay refused until a design decides how they map to Cloud Functions. A TypeScript
function keeps the script-bundle mode (hash of `index.mjs` and includes, handler `index.handler`,
`NODE_OPTIONS` set); finished-zip mode is for non-TypeScript Lambda functions (a zip goes up in the request,
50 MB at most). Local mode (`FunctionRouter.listen` and `fetch`) needs the in-process function in Go and
Python, so one declaration has to serve both.

## Compatibility

The Go binary MUST reproduce or read:

- `StateEntry.spec` objects, compared by canonical JSON, which sorts object keys and not arrays. The Go planner
  MUST build specs as maps (a Go `omitempty` would drop meaningful zeros such as `region: ""`), omit exactly the
  keys the TypeScript spreads omit, and reproduce array order, which uses `localeCompare` for `policies`,
  `secrets`, route keys and method routes and UTF-16 order for `actions` and `invokers`. Go's byte order differs
  for mixed case and for `{`, `/`, `_`. `localeCompare` without a locale depends on the host, so the TypeScript
  MUST pass an explicit locale and the Go port MUST use the same collation (for example
  `golang.org/x/text/collate`) with a test that proves it.
- JSON text inside option values (`cors`, `site_cache_control`, `site_include`, `site_exclude`, policy
  documents) is compared as bytes; the prototxt carries it already built, so Go reads it as text and never
  re-serializes it.
- The config-shaped side of an entry (`DesiredEntry.source` is not stored but drivers read it), other entries'
  state (`spec.policies`, `outputs.role_name`), the `incomplete` marker and its `previous` spec,
  `PartialApplyError`, `physical_name`, `imported`, `deps`, `refresh`, the `@output:` references resolved
  at apply, and the `outputs` keys other code consumes (`url`, `domain_name`, `id`, `api_id`, `status`,
  `role_name`, `project`, `url_map`, `address`, `vpc_id` and more).
- The store: `.cloudgear/state.json` (written with two-space indent, a newline and an atomic rename), the S3
  state with its `state.lock` and conditional writes, the `state.remote.json` marker and the
  `state.json.unsaved.*` recovery files.
- `endpoints.json`: the Go binary MUST write it after `apply` (also after a failure or no change), store or
  remove its copy in S3 and handle `state pull`; the TypeScript router and `CDN.url` and `CDN.fetch` read it
  (`CLOUDGEAR_ENDPOINTS`, `CLOUDGEAR_ENDPOINTS_FILE`, a search upward from the working directory, a
  provider-mismatch error), and the Go and Python libraries MUST read it the same way.
- The ownership markers read back from the cloud, which MUST be preserved: the `cloudgear:managed-by` tag (EC2
  `createdByCloudgear`), the GCP labels `cloudgear_managed-by` and `cloudgear_resource`, the ECR lifecycle
  description prefix `cloudgear:`, and the CloudFront origin ids `cloudgear-site` and `cloudgear-fn-` (reserved
  by `OWN_ORIGIN`). The `cloudgear:version` tag comes from `package.json` and nothing reads it back, so its value
  is not a compatibility constraint.
- Generated text the drivers produce: the CloudFront Function route code (`route-function.ts`, with its
  `localeCompare` ordering), the site manifest in `outputs.site_manifest`, and the `.cloudgear/build/` layout
  (`index.mjs`, `files/`, `INCLUDED_DIR`).
- A TypeScript bundle's `code` hash is the hash of what `Bun.build` writes, so a different recipe changes it, at
  the cost of one `UpdateFunctionCode` per function and no replacement, as already happens across machines and
  Bun versions. A user-built zip SHOULD be deterministic (fixed timestamps).

### The oracle

The TypeScript CLI and the scripts that recorded these oracles were removed. The recordings under `tests/oracle*/`,
the goldens in `cli/cmd/cloudgear/testdata/` and `cli/internal/generate/testdata/bundle-hashes.json` are the
reference now; the text below describes how they were recorded. A change to one MUST be made by hand and explained
in the pull request. The command-line goldens mask every bundle hash, because a bundle embeds absolute paths.

1. **The analyzer against the TypeScript analyzer.** `scripts/oracle-corpus.ts` (removed) ran `generate` on every fixture
   and example from the repository root, with a fixed project name and, for the four setups that read variables
   (`env-domain`, `env-forms`, `network/env`, `site/ok`), the environment their tests give them, and records
   success or the full error message. The corpus, measured in step 0 (two runs of the same script produced
   identical output):

   | Kind | Files | Succeed | Fail |
   | --- | --- | --- | --- |
   | Entries (declare resources or import a file that does) | 284 | 115 | 169 |
   | Imported by another file (helpers) | 10 | 0 | 10 |
   | Script handlers (named by path in a router) | 6 | 0 | 6 |
   | No declaration | 8 | 0 | 8 |
   | Type-check-only fixture | 1 | 0 | 1 |
   | Polymorph test files | 7 | 2 | 5 |

   The 199 errors have 193 distinct messages once the leading `file:line:` is removed from the first line. The
   169 failing entries are, apart from the cases the script now handles, deliberate negative fixtures that each pin
   one error text ("must be exported so it can be bundled on its own", "a wildcard covers exactly one label",
   "path param(s) missing from input type", and so on), so the errors are part of the oracle and not noise. 25
   files read the environment (13 of the entries) and 31 of the 115 successful entries produce warnings, so the
   warnings and the pinned environment are part of the oracle. The oracle MUST exclude the helpers, the script
   handlers, the files with no declaration and the type-check-only fixture, MUST list each setup that reads the
   environment with the environment it is run in, and MUST compare the full error message, not a prefix (65 of
   the 199 messages exceed 140 characters and 3 span lines). The two polymorph setups that succeed MAY be kept as
   entries. The tests assert on the analyzer's model and not on the prototxt, so the golden prototxt, warnings and
   errors are new work, regenerated by a script so they do not rot. For each entry the Go analyzer, given the same
   setup, MUST produce the same prototxt through the canonical emitter and the same errors, after this
   normalization: the working directory is the repository root (messages embed repo-relative paths), the project
   name is passed, `bundle.sha256` is recorded separately (see below), `source`, `bundle.path` and the `local.env`
   location are relative to the config directory, warning order is kept, and the tracked-env warning
   (`git ls-files`) is pinned by running in a fixed repository. There are no timestamps in the output.
   `ts/tests/fixture-types.test.ts` already type-checks the valid fixtures. Cases the TypeScript analyzer rejects for
   type reasons (`checkPathParams`, 2 entries) and cases it rejects because it does not fold imported constants
   are listed as exceptions, every one named. This is the strongest oracle in the plan.

   **The bundle hash.** The Bun command line (`bun build entry.ts --outfile x --target node --format esm
   --minify`) produced output byte-identical to the `Bun.build` call that `generate` uses for every bundle
   tried: the three functions of `examples/router-app`, a secrets function, a `jwtAuth` function, two functions
   with environment variables and an any-method function (Bun 1.4.4). Repeated runs gave the same hashes. The
   bundles that pull in `@google-cloud/storage` (through the blob package; the router-app functions and a few
   fixtures) embed the absolute path of their `node_modules` directory (`var __dirname="/.../node_modules/.bun/..."`),
   so for those the hash depends on where dependencies are installed: a copy of the app with its own
   `node_modules` produced different hashes, while the secrets and `jwtAuth` bundles were identical. Other bundles
   do not depend on the install location. Every hash also depends on the Bun version and on the source of each
   bundled `@cloudgear/*` file. The oracle MUST record `bundle.sha256` separately and MUST NOT compare it across
   machines or installs, and a Go `generate` MAY run the Bun command line without changing any hash.
2. **Config to entries.** Hooked `plan()` and `desiredEntries` in the TypeScript tests (`tests/helpers.ts`, removed, built
   `CloudgearConfig` objects directly), recorded each `(config, state)` pair and its entries, and require the Go
   planner, given the same prototxt, to produce the same entries after key sorting, array order preserved.
3. **Cross-language generation.** The same infrastructure written as `setup.ts`, `setup.py` and `setup.go` MUST
   produce the same prototxt after a defined normalization. The normalization list MUST name every
   language-specific field (`source` as `file:line`, `Function.source`, `bundle.path`, function names, which a
   TypeScript setup takes from the export or member name and Go and Python state explicitly) and the oracle
   MUST NOT silently ignore anything else. A grammar-conformance set per language belongs here too.
4. **The rest of the contract,** each with a named check: the text of `plan` and `--permissions` and the
   warnings and errors that tests assert, the state store's lock and conditional-write behavior, driver call
   order and retries, site-file hashing, the state file's bytes, the CloudFront Function text. The AWS test
   doubles (`fakeAws`, one `send(command)` stub with SDK v3 inputs) are rewritten for the Go SDK's per-service
   clients, and the TypeScript tests' calls are recorded as transcripts for the Go tests to replay.

## Port plan

Each step MUST be a pull request with an independent review, the TypeScript CLI MUST keep working, and each
step MUST name the oracle that proves parity. The analyzer comes first because it carries the risk and has the
best oracle; the planner and the drivers are independent of it, since both read the prototxt. Steps 1 to 4 give
TypeScript users a Go `generate`, `plan` and `apply` and are shippable alone; nothing ships to Go or Python
users before step 6. Step 7 MUST NOT start before every oracle matches and the owner has moved a live deployment.

0. **Inventory and checks.** The two checks are done and their results are in the oracle section: the Bun
   command line and the JavaScript API produce the same bundle hash, and the corpus is counted
   (`scripts/oracle-corpus.ts`, removed). Still to do: the compatibility items above as a checklist with the oracle for
   each, and where each shared piece of code lives. The config proto under buf is done (PR 110).
1. **Module and harness.** The Go module in this repository, `buf generate` for the config types, the
   canonical emitter and the reader with `decodeConfig`'s validation and golden files, the state types and
   stores (file and S3 with the lock), and the recording of the TypeScript analyzer's outputs for oracle 1. No
   user value yet; oracles 1 and 2 are set up here.
   Done in PR 1a: `cli/` module, `buf generate` into `cli/internal/configpb` (CI MUST fail when it is stale), the
   `cli/internal/prototxt` emitter and reader, and the recorded configs under `tests/oracle/`
   (recorded by `scripts/oracle-corpus.ts`, removed); Go tests re-encode every golden byte for
   byte. Done in PR 1b: `cli/internal/config` (`Decode`, a port of `decodeConfig` checked against
   `tests/oracle-decode/`, recorded by `scripts/oracle-decode.ts`, removed), `cli/internal/jsonx` (ordered JSON written like
   `JSON.stringify(v, null, 2)`) and `cli/internal/state` (read, write and atomic save, checked against
   `tests/oracle-state/`). Known divergences, none reachable from a file the TypeScript CLI wrote: the text of a JSON
   syntax error inside an attached origin or behavior comes from Go, not V8; lone UTF-16 surrogates in strings
   become U+FFFD; `memory_mb`, `timeout_s`, `reserved_concurrency` and `position` truncate fractions and read
   non-numbers as 0; list syntax on a non-repeated field keeps every value; options and query maps keep insertion
   order, not JavaScript's integer-first order, until they are serialized; and a state file whose `entries` is not an
   object is rejected at load. Done in PR 1c: `cli/internal/statestore` (location parsing, the local store, the S3 store
   with conditional writes, the lock, endpoints, `pull`, and the local mirror with its marker and backups), over a
   small `API` interface with an AWS SDK for Go v2 implementation. Known divergences: a lone surrogate cut by the 200-unit limit on the lock command becomes U+FFFD, and `Pull`, like the TypeScript, skips overwriting a differing local `state.json` without an error when its backup fails. It is tested against an in-memory bucket and a
   local HTTP server that checks the `If-Match` and `If-None-Match` headers and the error mapping; there is no
   recorded oracle for it. Still to do: `holdLock`, `preserveOnFailure` and the unsaved-state files, which belong
   with the commands. PR 1d records `plan` for oracle 2: `scripts/oracle-plan.ts` (removed) recorded `desiredEntries` (every entry with its
   ordered spec and deps) and `plan` (actions, changes and the plan text) for each recorded config against an empty
   state, the state its apply would leave and a drifted one. On a sample of 25 configs, one per combination of
   entry types, it adds states for imported entries, half-applied functions, a change in each function change
   group (code, config, permissions, auth, invokers) and in a resource spec, replaced resources and functions
   (churning dependants), missing resources and functions, and removal of everything (with deps, imported, and
   without deps). Synthetic configs pin the locale sort of policies, secrets and query keys against byte order, and
   six configs the planner rejects keep their error text. Everything lands under `tests/oracle-plan/` (7 MB). Go loads and rewrites the recorded states byte for byte now; the Go planner is checked against the rest in step 3.
2. **The analyzer for TypeScript.** The spike is done (see the analyzer section): the Go binder and module resolver on tree-sitter trees, run
   against the TypeScript analyzer on the cases the measurement left open (library-symbol identity, re-exports,
   `paths` and `extends`, workspace packages, member resolution, `export default <expression>`) and on
   `scanEnvUse`; its line count replaces the estimate below. Then the front end, the shared model and the Go
   derivation against oracle 1, with the whole of `generate`: `--project` and the project-name rule, `--invoker`
   (validated, sorted, de-duplicated), `--reserved-concurrency`, `--env-file` merged under the shell, `local.env`
   and `--no-local-env`, `--allow-missing-env`, the missing-variable check, the deletion of `<config>.env.json`, the
   tracked-env-file and `optionalEnv` warnings, the `previousAttached` carry-over and the `.cloudgear/build`
   layout. The Go binary writes `cloudgear.prototxt`; TypeScript handlers are bundled by a Bun subprocess.
   Progress of step 2, measured by `cli/internal/generate`'s oracle test, which runs the Go port on all 345
   recorded setups and compares the config, the warnings and the error text with the recorded TypeScript output. The
   matching setups are listed in `testdata/passing.txt`: a listed setup must keep matching, a newly matching
   one fails the test until it is listed, and a setup whose output differs fails it too (the port declines with
   `*Unsupported` instead). 1011 of 1054 match, none differ, 43 stop at a construct not ported yet. Read that
   number with its parts: 345 of the recorded configs are reproduced byte for byte, and 565 of the error
   cases match, of which 32 are only "no router found" on helper files; the other 306 are errors on the path the
   port covers. Slice 1: the router with `authenticated`, `.url()` routes to exported functions (named, arrow,
   aliased, default or re-exported), route `name`, the input type, the path-parameter check against an input
   type it can read, function naming and physical names, the environment scan's dynamic-access warning, and the
   errors on that path. Slice 2: `new BlobStore(...)` with `path`, `region` and directives, setup values read from
   constants and environment variables (`ConfigString`), the usage of each store by each function through the
   project code it reaches (operations, `grant`, a store passed around or used through `client()`), the
   permissions and environment variables that come from it, and the warning for use outside any function. The
   first review of slice 2 found nine groups, now fixed or declined and pinned by 19 fixtures under
   `tests/fixtures/router/blob/`: a call through a receiver whose type the port cannot read is declined whenever
   the project declares something of that name (it used to drop the permission), overloaded and redeclared
   declarations are declined, accessors are not traced, an imported constant is not followed, `typeof store` is a
   use, a module namespace used as a value is declined, directive comments follow the compiler's leading-comment
   rule, `options` skips spreads where the other readers do not, and a shorthand member `{ store }` names the
   store. Two remain as differences in output only: the order of module-level warnings when a store is
   reached through aliases, and the location of a warning for a destructured property name. The first review found twelve defects in it, now fixed and pinned by 28 new
   fixtures under `tests/fixtures/router/port/`: a router reached through a namespace or default import, the
   order functions and routers are found in (the compiler's program order for references, ts-morph's directory
   order for files), the export name the compiler picks when a function is exported twice, overloads, optional,
   union, defaulted and class input types, parenthesized or asserted handlers, string escapes, anonymous
   default handlers, `import R = require()`, UTF-16 slicing in messages and `export =`. Slice 3: `DNS`, `Cert` and `CDN` (site and router CDNs) and the router's `cert`: hostname and zone rules, wildcard
   certificates, the API Gateway and CloudFront domains, route conflicts CloudFront cannot serve, and their
   warnings, pinned by 32 fixtures under `tests/fixtures/router/dns/`. Declined: gcp certificates and CDNs, DNS
   tokens (secrets), `options` on a Cert, CDN or API (schema check), non-ASCII domains, and a config on disk with
   attached origins. Slice 4: the router options `region`, `project`, `optionalEnv`, `authenticate` (a hook, not `jwtAuth`), `rateLimit` and an empty `functionOptions`, with
   the direct-call checks they cause under a cert or CDN, pinned by 30 fixtures under `tests/fixtures/router/ropts/`.
   Unknown router options are ignored, as the TypeScript does. Declined: `policy`, `network` and a call as
   `authenticate`. Slice 5: the option schema check (`validateOptions`) for the aws types the port produces (S3, Lambda, CloudFront, Certificate), so `options` on a
   BlobStore, Cert, CDN or API, `priceClass`, `webAcl` and `functionOptions` are read, checked and written (sorted as
   `localeCompare` sorts), pinned by 59 fixtures under `tests/fixtures/router/optschema/`. The rules that parse JSON (`cors`, `site_include`,
   `site_exclude`, `site_cache_control`) are declined until the site slice. Slice 6: secrets: `new SecretStore(...)`, paths and names read in code (`app("NAME")`, references kept in variables or helpers), the router and route `env` option (arrays, maps, wildcard paths), DNS tokens, the checks and warnings that go with them (`checkSecrets`, the tracked env file warning), and the bundle's secret bindings passed to `Options.Bundle`. It also adds the missing plain-option warning for secret-looking `env.*` options. 51 fixtures under `tests/fixtures/router/secretflow/`. Route options other than `env` and `name` that the TypeScript ignores are now ignored here too. Slice 7: routes: script routes (`.url("GET", "/x", "./handler.ts")`, discovered across the project the way the TypeScript adds them, named after their path), member handlers (object members, static methods, methods of an exported instance, with the instance rules and messages), the route options `public`, `request`, `response`, `include` (expanded on disk) and `options`, and `jwtAuth` on the router (verification, anonymous functions, the CDN header rule). Unknown route options are ignored. 109 fixtures under `tests/fixtures/router/routes/`. `schedule`, `on` and `policies` come with decorators. Slice 8: policies: `new Policy(...)` (name and document validation, literal-only documents or a default `.json` import, key sorting, the broad-statement warnings), the router and route `policies` option, and the `@policy` decorator on class methods with its checks against what the method uses (the other decorators stay declined). 77 fixtures under `tests/fixtures/router/policyflow/`. Slice 9: schedules: cron validation (`normalizeCron` and EventBridge's two restrictions, with their messages), `schedule` on routes and the `@schedule` decorator on class methods (including methods that no route names, so a router may have only scheduled functions), query schedules, and the `schedule` and `query_schedule` config fields. 69 fixtures under `tests/fixtures/router/scheduleflow/`. Slice 10: events: `new EventBus(...)` (names, duplicates, the physical-name and environment-variable clashes), triggers (`bus.event("type")` or `{ type, source }`, through variables and arrays), the route `on` option and the `@on` decorator, publishes found in function code (`bus.publish`, through helpers and aliases, with the use-as-a-value warning), and the bus resources, `events:PutEvents` permissions, bus environment variables and `event` blocks in the config. 42 fixtures under `tests/fixtures/router/eventflow/`. Slice 11: `Database` (Neon), `Registry` and `Stream` declarations with the constructors' checks and messages, option readers for numbers and booleans, duplicate detection, and the `registry.`, `stream.` and `db.` resource blocks. 48 fixtures under `tests/fixtures/router/resflow/`. Slice 12: networks: the router `network` option and `network` on a cache or instance (`new Network(...)` held in a constant, with the constructor's checks and the clash with `functionOptions`), `Cache` (declaration, use by functions, the endpoint environment variable, the network a function runs in) and `Instance`, with the id and name clash errors. Template strings now decode escapes the way the compiler's cooked value does. 47 fixtures under `tests/fixtures/router/netflow/`. Slice 13: web sites: `new BlobStoreWebSite(...)` with every site option (index and error documents, CORS rules with their validators, `files` with include, exclude, prune and cache-control rules), the site directory listed and hashed as the TypeScript does (`internal/site`), and the JSON-valued site option rules. Bun's glob matching is reproduced and checked against a recorded corpus (`scripts/oracle-glob.ts`, `tests/oracle-glob/`) for the keys a site has; globs with an empty brace alternative are declined. 57 fixtures under `tests/fixtures/router/siteflow/`. Slice 14: the site `buildCommand` option (`files.buildCommand`, config `site_build_command`): validated like the TypeScript, stored in the config, and run by `site.Build` through `Analyzer.Build` before the files are listed; the oracle never runs it. Slice 15: gcp: `provider` profiles (function and bucket types, runtime, limits, reserved environment names, store actions), Cloud Function ids (`gcpFunctionID`), the router `project` option, GCS, Cloud Function, Certificate and CDN option schemas (GCS CORS origins), gcp Certs and CDNs (public bucket rule, the global-cert rule), cross-provider warnings, and the errors for features gcp lacks (schedules, include, request and response, EventBus). A gcp router that also declares buses, registries, caches, instances or streams is still declined. 31 fixtures under `tests/fixtures/router/gcpflow/`. Slice 16: numeric literals in every written form (hex, octal and binary, separators, leading and trailing points, exponents) are read like the TypeScript: option and key texts are `String(Number(literal))` (`jsonx.NumberLiteral`), and values are the `getLiteralValue` of ts-morph, which takes `parseInt` of the text unless it has a point, so `3e21` is 3 (`jsonx.LiteralValue`). Legacy octal (`017` is 15, `08` is 8) is read like the TypeScript scanner does; BigInt and numbers beyond the double range stay declined. 28 fixtures under `tests/fixtures/router/numflow/`. Slice 17: bundling (`internal/bundle`, `generate.Bundler`): by default a Bun subprocess runs the same `bundle.ts` the TypeScript CLI uses (shared file under `cli/internal/bundle/`, embedded in the binary), so bundle bytes and hashes are identical; a test compares the hashes of five fixtures with the TypeScript's. A project that does not use Bun names a bundler command (`Options.Bundler`, the `--bundler` flag of the Go CLI): the CLI writes the entry file beside the function's source, so its package imports resolve like the source's own, and runs the command through the shell from the project root with `CLOUDGEAR_ENTRY` (the entry file), `CLOUDGEAR_OUTFILE` (where the ESM bundle MUST be written), `CLOUDGEAR_NAME` and `CLOUDGEAR_PROVIDER`; the CLI then copies the included files, hashes the result and removes the entry file. With neither Bun nor a bundler command, bundling stops with a message that names both. Slice 18: the `cloudgear generate` command (`cli/cmd/cloudgear`): the options of the TypeScript CLI (`--config`, `--project`, `--invoker`, `--reserved-concurrency`, `--env-file`, `--local-env`, `--no-local-env`, `--no-build`, `--allow-missing-env`) plus `--bundler <command>`; it writes the config, keeps the attached origins of the config on disk (the setup cannot express them; the ones of a CDN that is gone are dropped with the TypeScript's warning), reports where each variable the code reads comes from (`generate.EnvReport`), updates the local dotenv file (`internal/localenv`, `internal/envfile`) and refuses when the code reads variables nothing provides. A test builds the binary and compares its config, local env file, standard output and warnings with the TypeScript CLI's on the same setups, including the bundle hashes. Command-line mistakes get the messages of Node's `parseArgs` and the reserved concurrency is judged as a JavaScript number, as a test against the TypeScript CLI checks. A setup the Go analyzer declines fails with a message that names the construct and points to the TypeScript CLI; the other commands (`plan`, `apply`, ...) answer that they are not in the Go CLI yet. Slice 19: the planner core (`internal/plan`): the entries a config wants (`DesiredEntries`: resources, functions, schedules, event rules, certificates, CDNs, API domains, attached origins, output references) and the actions that bring a state to them (`Plan`: create, update with the changed fields, replace, delete, forget, dependency order, deletion order) with the text of `formatPlan`. It rests on shared packages cut out of the analyzer and `generate`: `providers` (option schemas for every resource type, capabilities, config validation), `cron` (`toEventBridgeCron`), `routes` (CloudFront behaviors and conflicts) and `collate` (the ICU order of ASCII text, now including the space). A test decodes every recorded config, computes the desired entries and plans against the recorded states (applied, drifted, imported, incomplete, replaced and the rest) and compares the entries (key order of the specs included) and the plans with the TypeScript's: 439 configs match, 2 stay declined because they sort non-ASCII text. Slice 20: the `plan` command of the Go CLI (`--config`, `--state` or `$CLOUDGEAR_STATE` for S3 state, else `.cloudgear/state.json`): it reads and decodes the config, loads the state, plans, adds each site bucket's file changes (`plan.WithSiteChanges`: the manifest of uploaded files, the directory listed and checked against the hash `generate` stored, the new, changed and removed counts) and prints the plan. A test runs the binary and the TypeScript CLI on the same recorded configs and states and compares their output. `plan --permissions` is added in slice 23; `state` is added in slice 22. Slice 21: `check-dns` (`internal/dnscheck`): the zones and hosts a plan is about to need are looked up (the name servers of `/etc/resolv.conf` or `--dns-server`) and the problems and unchecked items are reported as the TypeScript does. The CLI sends the queries itself (a small DNS client in `internal/dnscheck`): one query per record type, in parallel, each with one try and a two second timeout, over UDP and over TCP when the answer is truncated, with neither the hosts file nor search domains, as Node's resolver behaves; errors read like Node's (`queryA ETIMEOUT host`). 15 scripted DNS tables, recorded from the TypeScript (`scripts/oracle-dnscheck.ts`, `tests/oracle-dnscheck/`), are answered identically, and the client is tested against a local DNS server. Without a `resolv.conf` (Windows) nothing is checked unless `--dns-server` is given. Slice 22: `cloudgear state` (`pull`, `push [--force] [--from <file>]`, `unlock --force`, `show`; `internal/statecmd`) with the same messages as the TypeScript CLI, over the S3 state store. `statestore.Hold` ports `holdLock`: `state push` takes the lock for its length, a first interrupt asks the run to finish its step and release the lock, a second exits with 130, and a release that takes more than 10 seconds is abandoned with a warning. A test runs the binary and the TypeScript CLI on the usage, no-remote, missing-config and bad-location cases; the command and the lock are tested against an in-memory bucket with S3's conditional writes (`statestore.MemoryAPI`). Slice 23: `plan --permissions` (`internal/permissions`): the access each function gets as a change from the state: store permissions with their intents, gcp role grants, secrets and their KMS keys, tracing, declared policies, replaced, imported and forgotten functions. The plan oracle now records the text for every plan, and all 1710 recorded texts match, malformed state entries included. Decorators the TypeScript ignores (any decorator on a getter, setter, property or class, and unknown decorators outside methods) no longer stop `generate`; an unknown decorator on a plain method (its arguments count as uses) and any decorator on a constructor (the bundler rejects it) still do. Slice 24: `cron<Type>`...`` (the grammar reads it as two comparisons) and a `__proto__` key with a plain value in a policy document (JavaScript adds no key for it) are read like the TypeScript; commands run through `cmd.exe /d /s /c` on Windows with the line passed as it is (`internal/shellcmd`, used by the site build and the bundler command); the Go CI job records the oracles in parallel. Slice 25: `Mailer` (`new Mailer("aws", dns, options)` held in a variable, the options `from`, `region`, `mailFromSubdomain`, `dmarcPolicy`, `configurationSet`, `driver`): the analyzer reads it, the config gets a `mailer` block, a function that uses it is granted `ses:SendEmail` on `mailer.<domain>`, and the planner wants one `@aws.SES` identity per mailer that depends on its DNS zone. The TypeScript CLI refuses a config with a `mailer`. The fixtures are under `cli/internal/generate/testdata/mailer/`, outside the recorded corpus. Slice 26: a foreign handler: `router.url("POST", "/hook", { zip: "./hook.zip", handler: "bootstrap", architecture: "arm64", name: "hook" })` (the zip is relative to the calling file or the project root; `handler` defaults to `bootstrap`, `name` to the zip's file name). The zip is copied into the build directory and the config gets an archive function on `provided.al2023` with the zip's SHA-256, its handler and architecture; routes with the same settings share one function, and `public`, `env`, `policies`, `schedule`, `on` and `options` apply as for any route, while `include`, `request` and `response` are refused. The zip must start with the zip signature, and a zip over 50 MB draws the direct-upload warning. A foreign handler has no analyzed code, so it gets only the permissions its `policies` name; it is refused on a router that verifies tokens unless its routes are `public: true`, and refused when a secret would be set as an environment variable (its code MUST read the secret itself). Foreign handlers need provider `aws`, and the TypeScript CLI refuses them. The TypeScript library takes the same object (`ForeignHandler`); locally it answers 500 because only a deployment runs the zip. Slice 27: `new DNS(provider, domain, { manageZone: true })` (aws only, literal boolean) makes the hosted zone a resource: the config gets a `dns_zone` block, the planner wants an `@aws.Route53Zone` entry named after the zone, and the certificates and mailer identities in that zone depend on it. Records stay unmanaged by the plan. The TypeScript CLI refuses a config with a `dns_zone`. Slice 28: `Table` (`const t = new Table("aws", "orders", { partitionKey, partitionKeyType?, sortKey?, sortKeyType?, ttlAttribute?, allowDestroy? })` held in a variable, with the TypeScript constructor's checks and messages): the config gets a `table.<name>` resource of type `@aws.DynamoDB` named `<project>-<name>`, each function that uses the table gets `CLOUDGEAR_TABLE_<NAME>` (the physical name) and `dynamodb:DeleteItem`, `GetItem`, `PutItem` and `Query` on it, and the planner creates the table before the function. The TypeScript CLI refuses a `Table` and a `Mailer` (both are read only by the Go CLI). Slice 29: `Database` on `aws` (`new Database("aws", name, { postgres?, size?, network?, allowDestroy? })`): the config gets a `db.<name>` resource of type `@aws.RDS` named `<project>-<name>` with the `pg_version`, `size`, network and `allow_destroy` options, in the router region; the TypeScript CLI refuses it, and the `region` option stays Neon-only. Slice 30: the Go front end (`internal/analyze/gofront`, `analyze.Go`, `internal/gobuild`): see "The Go front end". Fixtures are under `tests/fixtures/crosslang/`, outside the recorded corpus. What still stops `generate` is what needs the compiler's types (receivers and overloads), errors the bundler or the parser give, BigInt and infinite numbers, empty glob alternatives, lone surrogates, a `__proto__` that holds an object, an unknown decorator on a plain method, and the path-parameter checks, which wait for the decision to drop them. What stops the other
   76, by the first construct each meets: script routes 26,
   decorators 23, `BlobStoreWebSite` 14, `Network` 13, `SecretStore` 12, handlers that are members 11, `Cache` 10,
   `Policy` 9, `EventBus` 9, `Database` 7, `Stream`, `Registry` and `Instance` 6 each, route `schedule` 5, and
   router options (`region`, `project`, `functionOptions`, `authenticate`, `optionalEnv`) about 14. The Go port does
   not bundle: `generate.Options.Bundle` is required and the test supplies the masked hash, so a build without
   a bundler returns `*Unsupported`; errors that come from bundling, an import neither project code, a data
   file, a built-in nor an installed package, and a syntax error in a reached file are reported as not ported.
3. **Plan:** the planner for resources, certificates, CDNs, API domains and functions, `readSecretRef`,
   `check-dns`, `state`, `plan` and `plan --permissions`, against oracle 2.
4. **Drivers and `apply`, `destroy`, `import`,** one pull request per family, each against recorded transcripts:
   S3 and sites; certificates, DNS and CloudFront; API Gateway and schedules; the rest of AWS; GCP; Neon. This
   includes bundle reading and the hash check, `secrets`, the confirmation prompt with the lock and the
   interrupt handling, `invalidate`, `dump-distributions` and the apply flags (`--env`, `--tag`, `--author`,
   `--skip-dns-check`, `--allow-empty-remote`, `--ignore-unsaved`).
   Ported so far: `secrets set|list` (`internal/secrets`: SSM and Secrets Manager, `CLOUDGEAR_SECRETS_DRIVER=memory`),
   the stored-secrets check that `apply` runs before it deploys functions (`--skip-env-check` skips it), `invalidate`
   for CloudFront and Cloud CDN, and `dump-distributions` (`internal/distributions`). The TypeScript CLI has no GCP
   secret store, so the Go CLI has none either. `import` and the driver adopt hooks are ported too.
5. **Python and Go:** the front ends over the same model, the declaration half of the Go and Python libraries
   with constants generated from the protos, the cross-language oracle (3), the Go and Python functions runtimes
   and the settings mechanism, then non-TypeScript function deploy (finished-zip), then events, cache and the
   remaining libraries.
6. **Serving the libraries:** from GitHub only, with no npm, PyPI or Go proxy publishing for now (see
   [install.md](install.md)): TypeScript tarballs with rewritten inter-package dependencies and the CLI binaries
   on GitHub Releases, a Go module with its own `go.mod` and path-prefixed version tags, the Python package
   installed from git, a release workflow, and public CI for Go and Python (`setup-go`, `setup-python`, dependabot
   `gomod` and `pip`, CodeQL languages, a per-language mapping in `ts/scripts/changed-tests.ts`, CONTRIBUTING).
   Publishing to a registry MUST NOT be done without the owner's decision. The CLI resolves `@cloudgear/secrets` with
   `Bun.resolveSync` when bundling; that MUST keep working from a user project.
7. **Removal of the TypeScript CLI and analyzer,** keeping the TypeScript library. Done; the gaps are listed in
   "Where the port stands". `tests/polymorph.test.ts` and
   `tests/fixtures/polymorph/` are retired with polymorph.

A literal `import()` or `require()` of an app module is traced like a static import. A `const` taking it or
its names (through `.catch`, `.finally` or `await Promise.all([...])` too), a `.then` callback's parameter and
a member read off the awaited value grant what the code using them does. The module's top-level code, and
that of its static imports, counts too, except `new` of a cloudgear class and some calls on a declaration. A
`CDN`, `Cert` or `DNS` call is skipped only when every constructor argument behind it is plain data: a literal,
an array, an object with no `driver`, spread or method, a `const` holding one, another such `new`, `process.env`
(also `Bun.env` and `import.meta.env`), an `env` tag, those joined by `+`, `??` or `||`, or a secret reference. Anything else is traced in full. A `FunctionRouter` call is skipped
unless it is `fetch`, `fetchVia` or `invoke`; outside a function those are declined, except in a branch a Lambda
never takes (`import.meta.main`, `require.main === module`, a test that `AWS_LAMBDA_FUNCTION_NAME` is unset, perhaps through a `const`, or a
comparison of `process.argv[1]` with `import.meta.url`).
The calls made in a skipped call's arguments, and in the constructors behind it, still count, so the
secrets they read are kept. A driver registered with `registerDnsDriver` and the
like is seen only where the registering module is loaded with `import()`.

A `() => import()` loader counts only what is read from it in two cases: it sits in a `const` table that stays
in its file, holds only plain values and arrow functions, and every use calls it and reads the module in place;
or it is typed `() => Promise<{ default: T }>` (a function parameter, or a property in an annotated top-level
`const` table) and every call of it reads only `default`, with no cast or computed access. A table holding such a
property MUST hold only literals, arrows, objects and arrays, and MUST only be indexed, tested and have that
property called: passing it on, exporting it as the default, calling another method of an entry or reaching the
property by a key that is not a literal counts every export. An exported `const` holding the module
does not read it in place. A property reached by a key that is not a literal, or through `Object.values`, is not
seen as a call of it.

A read through a loader is declined as an unreadable receiver when the same call can yield something other than
a literal `import()`: another function in the table, or another argument for the parameter.

Where the loaded value goes anywhere else, its uses cannot be followed and every export counts. An export that
is not a function (a class instance, an object, a call result) counts with all its methods, unless each use
names a member whose declaration is known. A module that cannot lead to a `@cloudgear/*` package is not traced.
A default export that is not a function is traced in full where it is used, through a static import too, so an
app that generated before MAY now be refused for code that value holds. A static import of a destructured export
is traced too, and MAY be refused the same way. A top-level destructured `const` is traced
whole where another file uses one of its names.

A `require()` of a local `.js`, `.cjs`, `.mjs`, `.cts` or `.mts` file grants nothing, so code that needs a store
MUST NOT be loaded that way. Only a relative `.cjs` file of the app is warned about; `import()` of one is declined.

A call through an unreadable receiver is not declined when the handler's imports, literal `import()`s and
packages included, cannot lead to a `@cloudgear/*` package: no store can reach it. A computed import, an app
import that cannot be followed to its source, or a package depending on `@cloudgear/*` keeps it declined.

Size, from the TypeScript line counts at a ratio of about 1.3 to 1.5, as estimates and not measurements. The TypeScript
to port is `src` outside the analyzer (about 9,900 of its 12,542 lines) and `packages` (about 4,200 lines). The CLI,
drivers and shared package code give about 13,000 to 15,000 lines of Go for steps 3 and 4. The analyzer's TypeScript
front end (`src/analyze` is about 2,650 lines) and the derivation (about 900 lines in `generate.ts`, `providers.ts`,
`names.ts` and `routes.ts`) give about 4,000 to 5,000 lines of Go; the binder with module resolution, member typing and the environment scan is about 2,300
lines (measured by the step 2 spike). The Python and Go front ends are about
1,000 to 1,500 each; the declaration and client halves of the libraries about 3,700 Go and 3,000 Python; the
functions runtimes about 2,000 each. In all about 30,000 to 36,000 lines of production Go and Python and 12,000 to
15,000 of tests.

## What happens to polymorph

Its language, schema, evaluator, generators, access checks and CEL support are legacy: they MUST NOT receive new
features, and its README MUST say so. Most of its Go code (`syntax`, `eval`, `schema`, `gen/*`, `cmd`), the `.polymorph` test data and the committed
`cloudgear.binpb` are discarded. What is
reusable is its `runtime/blob` and `runtime/secrets` drivers, validators and tests (about 1,140 non-test lines
of Go, 765 of Python), the `CLOUDGEAR_BLOB_<NAME>` convention and the memory switches, and its test setups
(platform, shop, storefront) as a scenario inventory for the oracle. They MUST move into this public repository so
that users do not depend on a private one, and polymorph MUST NOT become a dependency. The schema additions of
cloudgear PR 106 (`Access`, named intents) are unused by the new design; removing them is a breaking change under
`buf breaking`, so it needs `reserved` fields or the owner's explicit decision.

## Open questions

The owner confirmed on 28 November 2026 ("Yes it should", after the measurement) that the Go analyzer covers
TypeScript as well as Python and Go. The rest MUST be decided before the step that needs it: 5 before step 1,
4 and the project-name rule before step 2 ends, 3 before step 2, 1 before step 5, 2 before step 6.

1. **The settings mechanism and the handler declaration for Go and Python.** How the route table,
   authentication settings and secret bindings reach a non-TypeScript function (environment variables or a
   config field), the shape of a route that names a built artifact (path, runtime, handler, architecture), how
   one declaration serves local mode, whether handler source is located so `generate` can report environment
   variables as `local.env` does for TypeScript, and whether a router that uses `jwtAuth` may hold
   non-TypeScript functions before a verifying runtime exists. Decided: declare them with each language's own
   idiom, Go functional options and Python positional and keyword arguments (`*args`, `**kwargs`), not a schema
   language. The exact fields follow from step 5's design and MUST be reviewed with it.
   Decided: the setup MUST be written in the application's language: TypeScript for a TypeScript app, Go for a Go
   app and Python for a Python app. The route table, authentication settings and secret bindings of a Go or
   Python function therefore live in its own source and are compiled or packaged with it. `generate` MUST read
   them with that language's front end. The runtime library MUST NOT depend on a settings variable or a settings
   file written by the CLI; `endpoints.json` (see Compatibility) is not a setting and stays. The Go and Python
   functions runtimes MUST be ported with the declaration half of `functions`, starting with the Go router
   declaration and its Lambda adapter. Still open in this item: the shape of a route that names a built artifact,
   and whether handler source is located so `generate` can report environment variables.
   Decided for Go: `functions.WithArtifact` on the router names the built zip, and the front end locates the handler
   source by walking the call graph (see "The Go front end"). The Python front end MUST mirror the declaration.
2. **Names and registries.** Decided: the Go libraries live under `github.com/elaous/cloudgear/go/<package>`
   and the Python distribution is named `cloudgear` (set in its `pyproject.toml`) with submodules `cloudgear.*`.
   Decided: everything is installed from GitHub only (see [install.md](install.md)); registry accounts and scopes
   are not needed for now.
3. **How TypeScript projects bundle.** Decided: a Bun subprocess of `cloudgear generate`, and the loss of
   `checkPathParams` in the Go port is acceptable.
4. **The Go version and the module path.** Decided: the owner accepted Go 1.26 and the module path
   `github.com/elaous/cloudgear/cli`; `cgofree` requires Go 1.26, so the CLI is built with it; the polymorph module is on `go 1.24`. The project-name rule for Go and Python projects.
5. **A third-party parser at 0.1.0.** Decided: the owner accepted `cgofree/tree-sitter`; the dependency is
   handled the Go way: pinned in `go.mod`, with `go mod vendor` if vendoring is needed (MIT permits it); no
   bespoke upgrade tooling.
6. **The TypeScript CLI is removed.** Its recorded outputs stay as the oracle (the Go CLI lacks
   nothing the TypeScript CLI had).
7. **Release.** Decided: the module path `github.com/elaous/cloudgear/cli` is final; binaries are built and
   released from GitHub Releases by `.github/workflows/release.yml`. Publishing to a registry is not planned (see
   [install.md](install.md)).
8. **Verification against real clouds.** The owner is arranging test accounts; credentials MUST reach the
   session through the environment's secrets settings and never through chat, and the environment's network
   policy MUST allow the provider endpoints. Until then drivers are verified against fakes only.
