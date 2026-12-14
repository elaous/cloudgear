---
name: go-cli-checks
description: Run the Go CLI checks that CI's go.yml runs (gofmt, go mod tidy, vet, tests) before pushing or merging a change under cli/ or go/. Use after editing Go code in cli/, before opening or merging its PR.
---

# Go CLI checks

Run from anywhere in the repository:

```
.claude/skills/go-cli-checks/check.sh
```

It installs the JavaScript workspace from `bun.lock` (the TypeScript front end resolves `@cloudgear/*` through
`node_modules`), then runs gofmt on `cli/`, `go mod tidy -diff` in `cli/` and `go/`, `go vet ./...` and
`go test ./...` in `cli/`.

Pass `go test` arguments to narrow the run while working, for example:

```
.claude/skills/go-cli-checks/check.sh ./internal/generate -run Graph
```

The full run takes a few minutes. It does not run `buf lint` or regenerate `cli/internal/configpb`; a change to a
`.proto` file MUST also follow the schema steps in CONTRIBUTING.md.

If a TypeScript front-end test fails with `No new FunctionRouter(...) found`, the `node_modules` links are stale;
the script's `bun install` fixes that on the next run.
