#!/usr/bin/env bash
set -euo pipefail
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
tape=${DEMO_TAPE:-${1:-}}
[[ -n "$tape" && -f "$tape" && "$tape" == *.tape ]] || {
  printf '%s\n' 'Supply DEMO_TAPE=/absolute/path/to/real-demo.tape. No demo or GIF is fabricated.' >&2
  exit 2
}
# VHS executes tape commands. Only run reviewed tapes with disposable real targets.
command -v ffmpeg >/dev/null || { printf '%s\n' 'Install ffmpeg for VHS.' >&2; exit 2; }
command -v ttyd >/dev/null || { printf '%s\n' 'Install ttyd for VHS.' >&2; exit 2; }
[[ -x dist/systems-console ]] || { printf '%s\n' 'Run make build brokers before recording.' >&2; exit 2; }
[[ -f dist/brokers/manifest.json ]] || { printf '%s\n' 'Run make brokers before recording.' >&2; exit 2; }
vhs=$(bash scripts/tools.sh vhs)
export PATH="$root/dist:$PATH"
exec "$vhs" "$tape"
