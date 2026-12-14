#!/usr/bin/env bash
# Runs the go.yml checks for cli/ that need no buf toolchain.
set -euo pipefail
root="$(git rev-parse --show-toplevel)"
cd "$root"
bun install --frozen-lockfile >/dev/null
unformatted="$(gofmt -l cli)"
if [ -n "$unformatted" ]; then
  echo "gofmt: $unformatted" >&2
  exit 1
fi
(cd cli && go mod tidy -diff)
(cd go && go mod tidy -diff)
cd cli
go vet ./...
if [ "$#" -gt 0 ]; then
  go test "$@"
else
  go test ./... 2>&1 | grep -v '\[no test files\]'
fi
