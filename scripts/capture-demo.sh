#!/usr/bin/env bash
set -euo pipefail

# Record only after the binary and private native-VM profile have been reviewed.
# Install FFmpeg (with ffprobe), ttyd, Python 3, and JetBrains Mono; then run
# `bash scripts/tools.sh vhs` (pinned VHS v0.10.0). This script never builds,
# installs tools, creates credentials, enrolls host keys, or starts/stops a VM.
#
# SYSTEMS_CONSOLE_DEMO_CONFIG=/absolute/private/demo-config.json \
# SYSTEMS_CONSOLE_DEMO_BINARY=/absolute/path/to/reviewed/systems-console \
#   bash scripts/capture-demo.sh
# Add --preflight to validate tools, paths, permissions, and profile authority
# without launching the application, opening SSH, or starting a recording.
#
# The profile must describe exactly one non-root loopback SSH VM with an explicit
# identity, pinned known-hosts file, disabled agent, and no ProxyJump. Give it a
# public demo display name. Use an explicit empty SSH config file to avoid local
# host discovery. Grant only /home/console/demo with content reads; process actions
# stay disabled. Optional service authority is restart of console-demo.service only.
# The tape observes that unit but does not execute a restart.
#
# Actual stage screenshots remain private under ignored .test/demo/. A decoded,
# 45–75 second capture replaces docs/assets/demo.gif only after VHS succeeds.
# Review those screenshots before committing or publishing the GIF.

fail() {
  printf 'capture-demo: %s\n' "$1" >&2
  exit 2
}

preflight=false
if [[ $# -gt 0 ]]; then
  [[ $# == 1 && $1 == --preflight ]] || fail 'Usage: bash scripts/capture-demo.sh [--preflight]'
  preflight=true
fi
[[ -n ${SYSTEMS_CONSOLE_DEMO_CONFIG:-} ]] || fail 'Set SYSTEMS_CONSOLE_DEMO_CONFIG to the reviewed private profile.'
[[ -n ${SYSTEMS_CONSOLE_DEMO_BINARY:-} ]] || fail 'Set SYSTEMS_CONSOLE_DEMO_BINARY to the reviewed executable.'
for tool in bash python3 ffmpeg ffprobe ttyd; do
  command -v "$tool" >/dev/null || fail "Install required recording tool: $tool."
done
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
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
    ssh_config = checked_path(settings.get("ssh_config"), "Empty SSH discovery config", private=True)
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
if [[ $preflight == true ]]; then
  printf '%s\n' 'Capture inputs accepted; no application, SSH connection, or recording was started.'
  exit 0
fi

umask 077
[[ ! -L .test/demo && ! -L docs/assets && ! -L docs/assets/demo.gif ]] || fail 'Recording paths must not be symlinks.'
mkdir -p -- .test/demo docs/assets
chmod 700 .test/demo
# Never promote an earlier recording if VHS cannot render this invocation.
rm -f -- .test/demo/demo.gif
"$vhs" docs/demo.tape
[[ -s .test/demo/demo.gif ]] || fail 'VHS did not produce a nonempty recording; no public asset was replaced.'
ffmpeg -v error -xerror -i .test/demo/demo.gif -f null -
seconds=$(ffprobe -v error -show_entries format=duration -of default=noprint_wrappers=1:nokey=1 .test/demo/demo.gif)
python3 - "$seconds" <<'PY'
import math
import sys

seconds = float(sys.argv[1])
if not math.isfinite(seconds) or not 45 <= seconds <= 75:
    sys.exit("capture-demo: Recording must last 45–75 seconds; no public asset was replaced.")
PY
mv -f -- .test/demo/demo.gif docs/assets/demo.gif
printf 'Recorded actual native SSH UI: docs/assets/demo.gif (%s seconds).\n' "$seconds"
printf '%s\n' 'Review real stage frames under .test/demo/ before publishing.'
