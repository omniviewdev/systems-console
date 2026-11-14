#!/usr/bin/env bash
set -euo pipefail
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
export GOWORK=off GOTOOLCHAIN=local
go=${GO:-go}
[[ $("$go" env GOVERSION) == go1.27.4 ]] || { printf '%s\n' 'Use Go 1.27.4; automatic toolchain download is disabled.' >&2; exit 2; }
case ${1:-lint} in
  lint) module=github.com/golangci/golangci-lint/v2/cmd/golangci-lint; version=v2.15.0; name=golangci-lint ;;
  vhs) module=github.com/charmbracelet/vhs; version=v0.10.0; name=vhs ;;
  *) printf '%s\n' 'Usage: bash scripts/tools.sh [lint|vhs]' >&2; exit 2 ;;
esac
suffix=
[[ $("$go" env GOHOSTOS) != windows ]] || suffix=.exe
output="$root/.tools/$name-$version$suffix"
if [[ ! -f "$output" ]]; then
  mkdir -p "$root/.tools"
  stage=$(mktemp -d "$root/.tools/.install.XXXXXXXX")
  trap 'rm -rf -- "$stage"' EXIT
  GOBIN="$stage" "$go" install "$module@$version"
  mv -- "$stage/$name$suffix" "$output"
fi
printf '%s\n' "$output"
