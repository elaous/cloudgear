# Contributing

Thanks for helping with cloudgear. Bug reports, fixes and documentation
improvements are welcome. For a larger change, open an issue first so the
approach can be agreed before you write it.

## Setup

You need [Bun](https://bun.sh) 1.x for the TypeScript packages and the schema tools. Work on the
CLI (`cli/`) or the Go libraries (`go/`) also needs Go 1.26.12, and work on the Python library (`python/`) needs
Python 3.10 or newer with `pip install -e "python[test]"`. The Go code generator needs
`protoc-gen-go` on your `PATH` (`go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.5`).

```sh
git clone https://github.com/elaous/cloudgear.git
cd cloudgear
bun install
```

## Checks

A pull request MUST pass these:

```sh
bun test              # the full suite (about 5 minutes)
bun run typecheck     # tsc --noEmit
bun run lint          # biome lint .
bunx buf lint         # the schema in proto/
```

A change under `cli/` MUST also pass:

```sh
gofmt -l cli                      # prints nothing
cd cli && go vet ./...
cd cli && go mod tidy -diff
cd cli && go test ./...
```

A change under `go/` MUST pass the same `gofmt`, `go vet` and `go mod tidy -diff` in `go/`, and
`cd go && go test ./...` (CI runs it with `-race`). A change under `python/` MUST pass
`cd python && pytest`.

The constants in `ts/packages/*/schema.gen.ts` come from `proto/`. After you edit a
`.proto` file, run `bun run schema` and commit the result; `ts/tests/schema.test.ts`
fails when they disagree. The Go config types in `cli/internal/configpb` come from the same files: run
`buf generate` and commit the result; CI fails when they are stale.

The checks behind AWS event publish, blob names and paths, table, secrets and
mail names, DNS names and CDN declarations are written once, in `clients/`. A
provider's own rules live in `clients/<provider>/`, and its Go and Python output is
one package per provider; TypeScript keeps each file in its service package.
`tools/gen-clients` imports the [polymorph](https://github.com/elaous/polymorph)
compiler and writes the Go, Python and TypeScript files listed in
`tools/gen-clients/main.go`. Those files MUST NOT be edited by hand:
change the `.proto`, run `scripts/gen-clients.sh` and commit the result. Name languages
(`scripts/gen-clients.sh go python`) to write only those; with none, it writes all three.
CI does not detect stale files; `cd tools/gen-clients && go test -count=1 ./...` does.

`bun test ts/tests/<file>.test.ts` runs one file while you work. Add or update a
test for every behavior change; fixtures for the analyzer live in
`tests/fixtures/`.

## Continuous integration

A pull request runs only the tests that your change can affect:
`ts/scripts/changed-tests.ts` maps each changed file under `ts/packages/` and `ts/tests/`
to its tests and to the tests of the modules that import it. The full suite
runs instead when a change touches `package.json`, `bun.lock`, `tsconfig*.json`,
`ts/scripts/`, `.github/workflows/`, `tests/fixtures/` or a shared module, and a
nightly run covers everything. A change to documentation alone runs no tests.
Type checking and linting always run.

To see what CI will run for your branch:

```sh
git diff --name-only origin/main...HEAD | bun ts/scripts/changed-tests.ts
```

## Code style

- Code explains itself through names and structure. Comments are for behavior
  a careful reader would not expect, or a constraint a refactor MUST keep, in
  about ten words or fewer.
- Do not narrate the change in source comments; put that context in the pull
  request description.
- Commit subjects are imperative ("Add X", not "Added X").
- In documentation and pull request descriptions, state obligations with
  RFC 2119 keywords (MUST, SHOULD, MAY).

## Pull requests

Keep a pull request to one change, describe what and why, and fill in the
template. Do not commit secrets, `.env` files, generated `.cloudgear/`
directories or `cloudgear.prototxt`.

By contributing you agree that your contribution is licensed under the
[MIT License](LICENSE), and you agree to follow the
[Code of Conduct](CODE_OF_CONDUCT.md). Report security problems as described in
[SECURITY.md](SECURITY.md), not in public issues.
