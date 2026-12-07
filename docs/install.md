# Install

cloudgear is installed from GitHub only. It is not published to npm, PyPI or the public Go module proxy. Every
command below uses a release version `X.Y.Z`; replace it with a version listed on the
[Releases page](https://github.com/elaous/cloudgear/releases).

## Versioning and tags

One release cuts every artifact together. The release workflow (`.github/workflows/release.yml`) runs when a tag
`vX.Y.Z` is pushed, and it MUST be the only thing that creates the other tags.

| Tag | Used by |
| --- | --- |
| `vX.Y.Z` | The GitHub Release and its assets (CLI binaries, TypeScript tarballs, Python sdist and wheel, `checksums.txt`), and the Python install from git |
| `cli/vX.Y.Z` | The Go CLI module `github.com/elaous/cloudgear/cli` |
| `go/vX.Y.Z` | The Go runtime module `github.com/elaous/cloudgear/go` |

The module tags carry a directory prefix because each Go module lives in a subdirectory; Go resolves
`github.com/elaous/cloudgear/go@go/vX.Y.Z` to the tag `go/vX.Y.Z`. All three tags point at the same commit, which
MUST be on `main`. Versions MUST be plain `X.Y.Z` (no pre-release suffix).

## Go CLI

Install with the Go toolchain (Go 1.26 or later):

```sh
go install github.com/elaous/cloudgear/cli/cmd/cloudgear@cli/vX.Y.Z
cloudgear --version
```

`go install` puts the binary in `$(go env GOBIN)`, or `$(go env GOPATH)/bin` when `GOBIN` is unset; that directory
MUST be on `PATH`. A binary built this way reports `cloudgear dev` for `--version`, because the version is injected
only into the release binaries.

Or download a prebuilt binary from the release. Binaries are named `cloudgear_X.Y.Z_<os>_<arch>`, with `.exe` on
Windows, for `os` in `linux`, `darwin`, `windows` and `arch` in `amd64`, `arm64`. They are built with
`CGO_ENABLED=0`.

```sh
V=X.Y.Z OS=linux ARCH=amd64
BASE=https://github.com/elaous/cloudgear/releases/download/v$V
curl -fsSLO $BASE/cloudgear_${V}_${OS}_${ARCH}
curl -fsSLO $BASE/checksums.txt
sha256sum --ignore-missing -c checksums.txt        # macOS: shasum -a 256 --ignore-missing -c checksums.txt
install -m 0755 cloudgear_${V}_${OS}_${ARCH} /usr/local/bin/cloudgear
cloudgear --version                                # cloudgear X.Y.Z
```

You MUST verify the checksum before running a downloaded binary. On Windows, compare
`(Get-FileHash cloudgear_X.Y.Z_windows_amd64.exe).Hash` with the matching line of `checksums.txt`
(case-insensitive).

## Go runtime

```sh
go get github.com/elaous/cloudgear/go@go/vX.Y.Z
```

Import packages as `github.com/elaous/cloudgear/go/<package>`, for example `.../go/table`.

The module lives in the `go/` subdirectory, so the version tag MUST be `go/vX.Y.Z`; a plain `vX.Y.Z` tag does not
select it. If the proxy at `proxy.golang.org` cannot fetch the module, Go falls back to cloning the repository
directly with git (`GOPROXY=https://proxy.golang.org,direct`), which needs your git credentials to work.

While the repository is private, you MUST tell Go not to use the public proxy or checksum database for it, and git
MUST be able to authenticate over HTTPS:

```sh
go env -w GOPRIVATE=github.com/elaous/cloudgear
# GOPRIVATE sets GONOPROXY and GONOSUMDB; set them explicitly only to differ.
git config --global url."https://<user>:<token>@github.com/".insteadOf "https://github.com/"
```

Use a credential helper or a `~/.netrc` entry instead of a token in the URL where you can. The same settings apply
to `go install` of the CLI.

## Python

```sh
pip install "cloudgear[aws] @ git+https://github.com/elaous/cloudgear.git@vX.Y.Z#subdirectory=python"
uv pip install "cloudgear[aws] @ git+https://github.com/elaous/cloudgear.git@vX.Y.Z#subdirectory=python"
uv add "cloudgear[aws] @ git+https://github.com/elaous/cloudgear.git@vX.Y.Z#subdirectory=python"
```

The extras are `aws` (boto3), `gcp` (google-cloud-storage) and `jwt` (PyJWT); combine them as `cloudgear[aws,gcp]`.
Requires Python 3.10 or later. In a `requirements.txt`, write the same requirement on one line without the command.

The package installed from git reports version `0.0.0`, because `python/pyproject.toml` is not edited per release.
The sdist and wheel attached to the release carry the real version and MAY be installed from their URLs instead:

```sh
pip install "cloudgear[aws] @ https://github.com/elaous/cloudgear/releases/download/vX.Y.Z/cloudgear-X.Y.Z-py3-none-any.whl"
```

For a private repository, use `git+ssh://git@github.com/elaous/cloudgear.git@vX.Y.Z#subdirectory=python`, or HTTPS
with a credential helper; the release asset URLs of a private repository need an authenticated download.

## TypeScript

Each `@cloudgear/*` workspace package is attached to the release as a tarball
`cloudgear-<name>-X.Y.Z.tgz` (for example `cloudgear-table-X.Y.Z.tgz` for `@cloudgear/table`). Install with Bun:

```sh
bun add https://github.com/elaous/cloudgear/releases/download/vX.Y.Z/cloudgear-table-X.Y.Z.tgz
```

The packages are TypeScript source (`exports` points at `.ts` files), so Bun consumes them directly.

Packages depend on each other (for example `@cloudgear/events` on `@cloudgear/debug`) with `workspace:*` in the
repository. `bun pm pack` replaces that with the plain version (`"@cloudgear/debug": "X.Y.Z"`), which no registry
serves, so a tarball packed that way cannot be installed. The release therefore runs
`bun ts/scripts/pack-release.ts X.Y.Z <out-dir>`, which packs each package with `bun pm pack` and then rewrites every
inter-package dependency to the URL of that package's tarball in the same release, and sets the version to `X.Y.Z`.
Installing one tarball then pulls its dependencies from the same release. Install every `@cloudgear/*` package you
use from the same version; mixing versions MAY install two copies of a shared package.

Asset URLs of a private repository need authentication, which `bun add` of a bare URL does not provide. In that
case, run `pack-release.ts` yourself with a third argument, the base URL where you host the tarballs, and install
from there:

```sh
bun ts/scripts/pack-release.ts X.Y.Z out https://packages.example.com/cloudgear/vX.Y.Z
```
