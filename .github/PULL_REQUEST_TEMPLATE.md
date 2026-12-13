## What and why

<!-- What this changes and why. Link the issue it fixes, if any. -->

## Checks

- [ ] `bun test` passes (or CI ran the affected tests)
- [ ] `bun run typecheck` and `bun run lint` pass
- [ ] `bunx buf lint` passes, and `buf generate` leaves no diff when `proto/` changed
- [ ] `cd cli && go test ./...` passes when `cli/` changed
- [ ] `cd go && go test ./...` passes when `go/` changed
- [ ] `cd python && pytest` passes when `python/` changed
- [ ] `gofmt -l`, `go vet ./...` and `go mod tidy -diff` are clean in each Go module changed
- [ ] Tests added or updated for behavior changes
- [ ] Documentation (README) updated when behavior or options changed
- [ ] No secrets, `.env` files, account IDs or personal data in the diff
