#!/usr/bin/env bash
# Copies the JavaScript port of otel-utils from a local clone.
set -euo pipefail
from=${1:?path to an otel-utils clone}
to="$(dirname "$0")/../ts/packages/functions/vendor/otel-utils"
cp "$from/ts/shape.mjs" "$from/ts/report.mjs" "$to/ts/"
cp "$from/spec/values.json" "$to/spec/"
cp "$from/LICENSE" "$to/"
git -C "$from" rev-parse HEAD >"$to/COMMIT"
