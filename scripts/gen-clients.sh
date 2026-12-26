#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../tools/gen-clients"
GOPRIVATE=github.com/elaous/polymorph exec go run . "$@"
