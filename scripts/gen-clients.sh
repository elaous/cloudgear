#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../tools/gen-clients"
exec go run . "$@"
