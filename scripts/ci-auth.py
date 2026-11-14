#!/usr/bin/env python3
"""Install short-lived HTTPS Git credentials only on an isolated GitHub runner."""

import hashlib
import json
import os
from pathlib import Path
import sys


def main():
    if os.environ.get("GITHUB_ACTIONS") != "true" or not os.environ.get("RUNNER_TEMP"):
        raise ValueError("This helper is only for isolated GitHub Actions runners")
    marker = Path(os.environ["RUNNER_TEMP"]) / "systems-console-netrc.json"
    home = Path.home()
    paths = [home / ".netrc"]
    if os.name == "nt":
        paths.append(home / "_netrc")
    if sys.argv[1:] == ["remove"]:
        if marker.exists():
            expected = json.loads(marker.read_text(encoding="utf-8"))
            for path in paths:
                if (str(path) in expected and path.is_file() and not path.is_symlink()
                        and hashlib.sha256(path.read_bytes()).hexdigest() == expected[str(path)]):
                    path.unlink()
            marker.unlink()
        return
    if sys.argv[1:] != ["install"]:
        raise ValueError("Usage: python3 scripts/ci-auth.py install|remove")
    token = os.environ.get("SYSTEMS_BROKER_READ_TOKEN", "")
    if not token or any(character.isspace() for character in token):
        raise ValueError("Configure readonly SYSTEMS_BROKER_READ_TOKEN repository secret for systems-broker")
    if marker.exists() or any(path.exists() or path.is_symlink() for path in paths):
        raise ValueError("Refusing to overwrite existing runner Git credentials")
    payload = ("machine github.com\nlogin x-access-token\npassword " + token + "\n").encode("utf-8")
    expected = {str(path): hashlib.sha256(payload).hexdigest() for path in paths}
    marker.write_text(json.dumps(expected), encoding="utf-8")
    for path in paths:
        descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(descriptor, "wb") as output:
            output.write(payload)


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError) as error:
        print("CI authentication failed: " + str(error), file=sys.stderr)
        sys.exit(1)
