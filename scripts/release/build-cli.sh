#!/usr/bin/env bash
# Usage: build-cli.sh <X.Y.Z> <out-dir>
set -euo pipefail

version="${1:?version}"
out="$(mkdir -p "${2:?out-dir}" && cd "$2" && pwd)"
cd "$(dirname "$0")/../../cli"

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  goos="${target%/*}"
  goarch="${target#*/}"
  ext=""
  [ "$goos" = windows ] && ext=".exe"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath \
    -ldflags "-s -w -X main.version=${version}" \
    -o "${out}/cloudgear_${version}_${goos}_${goarch}${ext}" ./cmd/cloudgear
done
