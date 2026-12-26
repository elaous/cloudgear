#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT

"${POLYMORPH:-polymorph}" compile --lang go,python,typescript --out "$out" clients/aws/events.proto

cp "$out/typescript/events.ts" ts/packages/events/aws.gen.ts
cp "$out/go/cloudgearawsv1/events.go" go/events/internal/cloudgearawsv1/events.go
cp "$out/python/cloudgear_aws_v1/events.py" python/src/cloudgear/_events_aws.py
