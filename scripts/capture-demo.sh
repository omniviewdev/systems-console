#!/usr/bin/env bash
set -euo pipefail

# Record only after the binary and private native-VM profile have been reviewed.
# Install FFmpeg (with ffprobe), ttyd, Python 3, and JetBrains Mono; then run
# `bash scripts/tools.sh vhs` (pinned VHS v0.10.0). This script never builds,
# installs tools, creates credentials, enrolls host keys, or starts/stops a VM.
#
# SYSTEMS_CONSOLE_DEMO_CONFIG=/absolute/private/demo-config.json \
# SYSTEMS_CONSOLE_DEMO_BINARY=/absolute/path/to/reviewed/systems-console \
#   bash scripts/capture-demo.sh --proof
#
# --preflight validates inputs without starting the application or opening SSH.
# --proof captures each native view separately at both sizes; an optional size resumes one.
# --proof-managers omits Overview when reviewing an independent manager-only build.
# --proof-overview reviews only the completed native dashboard at both sizes.
# --record captures a fresh 120x40 candidate after the proof images are approved.
# --promote moves only the visually accepted candidate to docs/assets/demo.gif;
# it neither connects nor requires the private VM credentials.
#
# The profile must describe exactly one non-root loopback SSH VM with an explicit
# identity, pinned known-hosts file, disabled agent, and no ProxyJump. Give it a
# public demo display name. Use an explicit empty SSH config file to avoid local
# host discovery. Grant only /home/console/demo with content reads; process actions
# stay disabled. Optional service authority is restart of console-demo.service only.
# The tape observes that unit but does not execute a restart.
#
# Captures and actual stage PNGs stay private under ignored .test/demo/compact/.
# The runner checks real PTY geometry and GIF decoding; final recordings must last 45–75 seconds.
# Nothing replaces the public GIF until the explicit --promote step.

fail() {
  printf 'capture-demo: %s\n' "$1" >&2
  exit 2
}
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"

usage='Usage: bash scripts/capture-demo.sh --preflight | --proof [120x40|80x24] | --proof-managers [120x40|80x24] | --proof-overview [120x40|80x24] | --record | --promote'
[[ $# -le 2 ]] || fail "$usage"
proof_views=(overview processes files packages services)
case ${1:---record} in
  --preflight) mode=preflight ;;
  --proof) mode=proof ;;
  --proof-managers) mode=proof; proof_views=(processes files packages services) ;;
  --proof-overview) mode=proof; proof_views=(overview) ;;
  --record) mode=record ;;
  --promote) mode=promote ;;
  *) fail "$usage" ;;
esac
proof_size=${2:-both}
if [[ $mode == proof ]]; then
  [[ $proof_size == both || $proof_size == 120x40 || $proof_size == 80x24 ]] || fail "$usage"
else
  [[ $# -le 1 ]] || fail "$usage"
fi
capture_root=.test/demo/compact
if [[ $mode == promote ]]; then
  candidate="$capture_root/candidate/capture.gif"
  for path in .test/demo "$capture_root" "$capture_root/candidate" "$candidate" docs/assets docs/assets/demo.gif; do
    [[ ! -L $path ]] || fail 'Recording paths must not be symlinks.'
  done
  [[ -f $candidate && -s $candidate && -O $candidate ]] || fail 'No owned candidate GIF exists; record and visually review one first.'
  mkdir -p -- docs/assets
  mv -f -- "$candidate" docs/assets/demo.gif
  printf '%s\n' 'Promoted visually accepted native SSH capture: docs/assets/demo.gif'
  exit 0
fi
[[ -n ${SYSTEMS_CONSOLE_DEMO_CONFIG:-} ]] || fail 'Set SYSTEMS_CONSOLE_DEMO_CONFIG to the reviewed private profile.'
[[ -n ${SYSTEMS_CONSOLE_DEMO_BINARY:-} ]] || fail 'Set SYSTEMS_CONSOLE_DEMO_BINARY to the reviewed executable.'
for tool in bash python3 ffmpeg ffprobe ttyd; do
  command -v "$tool" >/dev/null || fail "Install required recording tool: $tool."
done
vhs="$root/.tools/vhs-v0.10.0"
[[ -x "$vhs" ]] || fail 'Install pinned VHS first: bash scripts/tools.sh vhs'
[[ -f docs/demo.tape ]] || fail 'The reviewed docs/demo.tape is missing.'
export SYSTEMS_CONSOLE_DEMO_CONFIG SYSTEMS_CONSOLE_DEMO_BINARY

# Validate without printing target addresses, paths, profile contents, or keys.
SYSTEMS_CONSOLE_DEMO_PROFILE=$(python3 - <<'PY'
import json
import os
import re
import stat
import sys
from pathlib import Path


def require(condition, message):
    if not condition:
        raise ValueError(message)


def checked_path(value, label, *, private=False, executable=False, directory=False):
    require(isinstance(value, str) and value and Path(value).is_absolute(),
            f"{label} must be an explicit absolute path.")
    path = Path(value)
    info = path.lstat()
    expected = stat.S_ISDIR if directory else stat.S_ISREG
    require(expected(info.st_mode), f"{label} must be a real {'directory' if directory else 'regular file'}, not a symlink.")
    require(info.st_uid == os.getuid(), f"{label} must belong to the current user.")
    require(not info.st_mode & (0o077 if private else 0o022),
            f"{label} permissions must be {'owner-only' if private else 'not group/world-writable'}.")
    require(os.access(path, os.R_OK | (os.X_OK if executable or directory else 0)),
            f"{label} is not accessible with the required permissions.")
    if private:
        parent = path.parent.stat()
        require(stat.S_ISDIR(parent.st_mode) and parent.st_uid == os.getuid()
                and not parent.st_mode & 0o077,
                f"{label} must be inside an owner-only directory.")
    return path


try:
    profile = checked_path(os.environ["SYSTEMS_CONSOLE_DEMO_CONFIG"], "Demo config", private=True)
    checked_path(os.environ["SYSTEMS_CONSOLE_DEMO_BINARY"], "Demo binary", executable=True)
    require(profile.stat().st_size <= 1024 * 1024, "Demo config exceeds the 1 MiB bound.")
    settings = json.loads(profile.read_text(encoding="utf-8"))
    require(isinstance(settings, dict) and settings.get("version") == 1, "Use configuration schema version 1.")
    servers = settings.get("servers")
    require(isinstance(servers, list) and len(servers) == 1 and isinstance(servers[0], dict),
            "Demo config must contain exactly one disposable SSH profile.")
    server = servers[0]
    require(not server.get("local") and server.get("host") in ("127.0.0.1", "::1"),
            "Demo SSH must target a literal loopback address, never an implicit or production host.")
    require(server.get("user") == "console", "Use the disposable non-root console VM account.")
    port = server.get("port")
    require(type(port) is int and 1 <= port <= 65535, "Set an explicit SSH forwarding port.")
    identifier = server.get("id", "")
    require(isinstance(identifier, str) and re.fullmatch(r"[A-Za-z0-9_-]{1,128}", identifier),
            "Use a portable explicit demo profile ID.")
    require(server.get("agent_socket") == "none" and server.get("identities_only") is True,
            "Disable the SSH agent and enable identities_only.")
    require(not server.get("proxy_jump") and not server.get("certificate_files"),
            "Demo capture accepts direct pinned-key SSH only, with no hops or certificates.")
    for field, label in (("identity_files", "Demo identity"), ("known_hosts_files", "Pinned known-hosts file")):
        values = server.get(field)
        require(isinstance(values, list) and len(values) == 1, f"Set exactly one {label.lower()}.")
        checked_path(values[0], label, private=field == "identity_files")
    ssh_config = checked_path(settings.get("ssh_config"), "Empty SSH discovery config")
    require(ssh_config.stat().st_size <= 4096, "SSH discovery config must be empty or comments only.")
    require(all(not line.strip() or line.lstrip().startswith("#")
                for line in ssh_config.read_text(encoding="utf-8").splitlines()),
            "SSH discovery config must be empty or comments only.")
    require(not settings.get("local_broker") and not server.get("broker"),
            "Use explicit reviewed remote broker artifacts, not a local broker override.")
    checked_path(settings.get("artifact_dir"), "Broker artifact directory", directory=True)
    checked_path(settings.get("manifest"), "Broker manifest")
    roots = server.get("filesystem_roots")
    require(isinstance(roots, list) and len(roots) == 1 and isinstance(roots[0], dict)
            and roots[0].get("path") == "/home/console/demo" and roots[0].get("read_content") is True,
            "Grant only /home/console/demo with explicit content reads.")
    require(not server.get("process_control"), "Process-control authority must remain disabled for capture.")
    grants = server.get("service_grants") or []
    require(isinstance(grants, list), "Service grants must be a list.")
    for grant in grants:
        require(isinstance(grant, dict) and grant.get("manager") == "systemd"
                and grant.get("scope") == "system" and grant.get("units") == ["console-demo.service"]
                and grant.get("actions") == ["restart"],
                "Optional service authority must be exactly systemd/system console-demo.service restart.")
    print(identifier)
except (OSError, UnicodeError, ValueError, TypeError, KeyError) as error:
    message = str(error) if isinstance(error, ValueError) and not isinstance(error, json.JSONDecodeError) else "Cannot read the required private files or valid profile JSON."
    print("capture-demo: " + message, file=sys.stderr)
    sys.exit(2)
PY
)
export SYSTEMS_CONSOLE_DEMO_PROFILE
if [[ $mode == preflight ]]; then
  printf '%s\n' 'Capture inputs accepted; no application, SSH connection, or recording was started.'
  exit 0
fi

verify_recording() {
  local recording=$1 kind=$2 seconds
  [[ -s $recording ]] || fail 'VHS did not produce a nonempty recording; no public asset was replaced.'
  ffmpeg -v error -xerror -i "$recording" -f null -
  seconds=$(ffprobe -v error -show_entries format=duration -of default=noprint_wrappers=1:nokey=1 "$recording")
  if [[ $kind == record ]]; then
    python3 - "$seconds" <<'PY'
import math
import sys

seconds = float(sys.argv[1])
if not math.isfinite(seconds) or not 45 <= seconds <= 75:
    sys.exit("capture-demo: Recording must last 45–75 seconds; no public asset was replaced.")
PY
  fi
  printf '%s' "$seconds"
}

capture() {
  local columns=$1 rows=$2 label=$3 width=$4 height=$5 view=${6:-}
  local current="$capture_root/current" destination="$capture_root/$label"
  local actual_rows actual_columns seconds tape=docs/demo.tape
  for path in .test/demo "$capture_root" "$capture_root/layout.tape" "$current" "$destination"; do
    [[ ! -L $path ]] || fail 'Recording paths must not be symlinks.'
  done
  umask 077
  mkdir -p -- "$capture_root"
  chmod 700 .test/demo "$capture_root"
  # These directories contain only this runner's generated recording artifacts.
  rm -rf -- "$current"
  mkdir -- "$current"
  if [[ $label == candidate ]]; then
    # A failed fresh recording must never leave an older GIF promotable.
    rm -f -- "$destination/capture.gif"
  fi
  cat > "$capture_root/layout.tape" <<TAPE
Set Shell bash
Set Width $width
Set Height $height
Set FontFamily "JetBrains Mono"
Set FontSize 16
Set LetterSpacing 1
Set LineHeight 1.15
Set Padding 16
Set WindowBar Colorful
Set BorderRadius 8
Set Framerate 10
Set TypingSpeed 65ms
Set CursorBlink false
Set Theme { "background": "#0b1220", "foreground": "#dbe6f0", "black": "#172133", "red": "#ef7d88", "green": "#88c9a1", "yellow": "#e5c27c", "blue": "#8aaef0", "magenta": "#bca1e8", "cyan": "#7bced7", "white": "#dbe6f0", "brightBlack": "#64748b", "brightRed": "#ff9ca5", "brightGreen": "#a4e2ba", "brightYellow": "#f5d99b", "brightBlue": "#acc8ff", "brightMagenta": "#d5bcff", "brightCyan": "#a2e8ee", "brightWhite": "#f5f8fc", "selection": "#263c58", "cursor": "#a2e8ee" }
Env TERM "xterm-256color"
Env COLORTERM "truecolor"
TAPE
  export SYSTEMS_CONSOLE_DEMO_COLUMNS=$columns SYSTEMS_CONSOLE_DEMO_ROWS=$rows
  export SYSTEMS_CONSOLE_DEMO_SIZE_FILE="$root/$current/tty-size.txt"
  unset NO_COLOR
  if [[ -n $view ]]; then
    python3 - "$view" "$current/proof.tape" <<'PY'
import re
import sys
from pathlib import Path

text = Path("docs/demo.tape").read_text(encoding="utf-8")
parts = re.split(r"(?m)^# View: ([a-z]+)\n", text)
sections = dict(zip(parts[1::2], parts[2::2]))
preamble = parts[0]
view = sys.argv[1]
if view == "overview":
    body = preamble
else:
    preamble = preamble[:preamble.index("\nShow\n") + len("\nShow\n")]
    preamble += "Wait+Screen@15s /●/\n"
    body = preamble + sections[view]
ending = text[text.rindex("\nCtrl+c\n") + 1:]
Path(sys.argv[2]).write_text(body + "\n" + ending, encoding="utf-8")
PY
    tape="$current/proof.tape"
  fi
  "$vhs" "$tape"
  read -r actual_rows actual_columns < "$current/tty-size.txt"
  [[ $actual_rows == "$rows" && $actual_columns == "$columns" ]] || fail 'Actual PTY dimensions differ from the requested proof size.'
  seconds=$(verify_recording "$current/capture.gif" "$mode")
  cp -- "$capture_root/layout.tape" "$current/layout.tape"
  rm -rf -- "$destination"
  mkdir -p -- "$(dirname -- "$destination")"
  mv -- "$current" "$destination"
  printf 'Captured actual %sx%s native SSH UI (%s seconds): %s/\n' "$columns" "$rows" "$seconds" "$destination"
}

case $mode in
  proof)
    for view in "${proof_views[@]}"; do
      if [[ $proof_size != 80x24 ]]; then
        capture 120 40 "proof-120x40/$view" 1280 1100 "$view"
      fi
      if [[ $proof_size != 120x40 ]]; then
        capture 80 24 "proof-80x24/$view" 864 672 "$view"
      fi
    done
    printf '%s\n' 'Review the requested proof images. Both sizes and all views need acceptance before --record; no public GIF was replaced.'
    ;;
  record)
    capture 120 40 candidate 1280 1100
    printf '%s\n' 'Review the fresh candidate before --promote. No public GIF was replaced.'
    ;;
esac
