#!/usr/bin/env python3
"""Build offline bundles from the exact Go module graph, without local replacements."""

import argparse
import gzip
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parent.parent
DIST = ROOT / "dist"
GO = os.environ.get("GO", "go")
GO_VERSION = "go1.27.4"
BROKER = "github.com/omniviewdev/systems-broker"
TARGETS = tuple((system, arch) for system in ("linux", "darwin", "windows")
                for arch in ("amd64", "arm64"))
ENV = dict(os.environ, GOWORK="off", GOTOOLCHAIN="local", GOFLAGS="")
VERIFY = '''package main
import (
    "os"
    "github.com/omniviewdev/systems-broker/pkg/bootstrap"
)
func main() {
    data, err := os.ReadFile(os.Args[1])
    if err != nil { panic(err) }
    if _, err = bootstrap.ParseManifest(data, nil, nil); err != nil { panic(err) }
}
'''


def run(*args, cwd=ROOT, capture=False, env=None):
    result = subprocess.run(args, cwd=cwd, env=env or ENV, check=True,
                            stdout=subprocess.PIPE if capture else None, text=True)
    return result.stdout if capture else None


def json_stream(text):
    decoder = json.JSONDecoder()
    while text.strip():
        value, end = decoder.raw_decode(text.lstrip())
        yield value
        text = text.lstrip()[end:]


def pinned(module):
    if module.get("Replace"):
        raise ValueError("Release builds reject replaced module: " + module["Path"])
    if not module.get("Main") and not module.get("Version"):
        raise ValueError("Release builds require versioned modules: " + module["Path"])
    return module


def graph(cwd):
    return [pinned(module) for module in json_stream(
        run(GO, "list", "-mod=readonly", "-m", "-json", "all", cwd=cwd, capture=True))]


def write_json(path, value):
    path.write_text(json.dumps(value, indent=2, sort_keys=True) + "\n", encoding="utf-8")


def digest(path):
    checksum = hashlib.sha256()
    with path.open("rb") as source:
        for block in iter(lambda: source.read(1024 * 1024), b""):
            checksum.update(block)
    return checksum.hexdigest()


def binary_name(system):
    return "systems-console" + (".exe" if system == "windows" else "")


def build(cwd, package, output, target):
    env = dict(ENV, CGO_ENABLED="0", GOOS=target[0], GOARCH=target[1],
               GOAMD64="v1", GOARM64="v8.0")
    run(GO, "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
        "-ldflags=-s -w -buildid=", "-o", str(output), package, cwd=cwd, env=env)


def broker_metadata():
    modules = graph(ROOT)
    selected = next(module for module in modules if module["Path"] == BROKER)
    downloaded = pinned(json.loads(run(GO, "mod", "download", "-json",
                                      BROKER + "@" + selected["Version"], capture=True)))
    if not downloaded.get("Sum") or not downloaded.get("Dir"):
        raise ValueError("Pinned broker source/checksum unavailable; populate Go module cache first")
    commit = downloaded.get("Origin", {}).get("Hash", "")
    if not re.fullmatch(r"[0-9a-f]{40,64}", commit):
        # A pseudo-version carries a reviewed revision even with an offline proxy cache.
        match = re.search(r"-([0-9a-f]{12,64})$", selected["Version"])
        if not match:
            raise ValueError("Broker module metadata has no source revision")
        commit = match.group(1)
    return selected, downloaded, commit


def brokers(stage):
    selected, downloaded, commit = broker_metadata()
    source = Path(downloaded["Dir"])
    graph(source)  # Reject replacements in the broker's own build graph as well.
    entries = []
    destination = stage / "brokers"
    destination.mkdir()
    for target in TARGETS:
        system, arch = target
        name = "systems-broker_{}_{}_{}{}".format(
            selected["Version"], system, arch, ".exe" if system == "windows" else "")
        output = destination / name
        build(source, "./cmd/broker", output, target)
        entries.append(dict(name=name, platform=system, arch=arch,
                            version=selected["Version"], size=output.stat().st_size,
                            sha256=digest(output), protocol=dict(min=1, max=1),
                            build=dict(commit=commit, time=selected["Time"],
                                       go_version=GO_VERSION, cgo_enabled=False)))
    write_json(destination / "manifest.json", dict(schema_version=1, artifacts=entries))
    # Use the pinned SDK parser, not a second approximation of its strict schema.
    verifier = stage / "verify-manifest.go"
    verifier.write_text(VERIFY, encoding="utf-8")
    native = dict(ENV, CGO_ENABLED="0",
                  GOOS=run(GO, "env", "GOHOSTOS", capture=True).strip(),
                  GOARCH=run(GO, "env", "GOHOSTARCH", capture=True).strip())
    run(GO, "run", "-mod=readonly", str(verifier), str(destination / "manifest.json"),
        cwd=source, env=native)
    verifier.unlink()
    write_json(destination / "module.json", {
        key: downloaded[key] for key in ("Path", "Version", "Sum", "GoModSum", "Origin")
        if key in downloaded})
    return source


def legal(name):
    lower = name.lower()
    return lower == "unlicense" or any(
        lower == stem or lower.startswith(tuple(stem + suffix for suffix in (".", "-", "_")))
        for stem in ("license", "licence", "copying", "notice", "copyright", "authors", "patents"))


def copy_legal(source, destination):
    found = False
    for path in sorted(source.rglob("*")):
        relative = path.relative_to(source)
        if not path.is_file() or not (legal(path.name) or any(
                part.lower() == "licenses" for part in relative.parts[:-1])):
            continue
        if path.is_symlink():
            raise ValueError("Refusing symlink license: " + str(path))
        output = destination / relative
        output.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(path, output)
        if len(relative.parts) == 1 and path.name.lower().startswith(("licen", "copying", "unlicense")):
            found = True
    if not found:
        raise ValueError("Complete root license unavailable: " + str(source))


def compliance(stage, broker_source, version):
    destination = stage / "licenses"
    destination.mkdir()
    shutil.copyfile(ROOT / "LICENSE", destination / "systems-console-LICENSE")
    selected = {}
    for cwd in (ROOT, broker_source):
        for module in graph(cwd):
            if not module.get("Main"):
                selected[(module["Path"], module["Version"])] = module
    inventory = []
    source_files = []
    for name, revision in sorted(selected):
        metadata = json.loads(run(GO, "mod", "download", "-json", name + "@" + revision,
                                  capture=True))
        if not metadata.get("Sum") or not metadata.get("Zip"):
            raise ValueError("Pinned dependency source archive unavailable: " + name)
        copy_legal(Path(metadata["Dir"]), destination / "modules" / (name + "@" + revision))
        inventory.append(dict(path=name, version=revision, sum=metadata["Sum"]))
        source_files.append(("modules/" + name + "@" + revision + ".zip", Path(metadata["Zip"]), False))
    goroot = Path(run(GO, "env", "GOROOT", capture=True).strip())
    copy_legal(goroot, destination / "go")
    (destination / "go" / "VERSION").write_text(GO_VERSION + "\n", encoding="utf-8")
    for relative in ("THIRD_PARTY_NOTICES.md", "ebpf/lifecycle.bpf.c", "ebpf/minimal.h",
                     "ebpf/NOTICE", "scripts/generate-bpf.sh"):
        output = destination / "systems-broker" / relative
        output.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(broker_source / relative, output)
    write_json(destination / "modules.json", dict(version=version, go_version=GO_VERSION, modules=inventory))
    return source_files


def tree_files(root, prefix=""):
    for path in sorted(root.rglob("*")):
        if path.is_symlink():
            raise ValueError("Refusing symlink in bundle: " + str(path))
        if path.is_file():
            name = (Path(prefix) / path.relative_to(root)).as_posix()
            yield name, path, path.parent.name == "brokers" and path.name.startswith("systems-broker_")


def archive(output, files):
    """Normalize order, owners, permissions, and timestamps across host operating systems."""
    files = sorted(files, key=lambda item: item[0])
    if output.suffix == ".zip":
        with zipfile.ZipFile(output, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as bundle:
            for name, path, executable in files:
                entry = zipfile.ZipInfo(name, date_time=(1980, 1, 1, 0, 0, 0))
                entry.create_system = 3
                entry.external_attr = (0o100755 if executable else 0o100644) << 16
                entry.compress_type = zipfile.ZIP_DEFLATED
                with path.open("rb") as source, bundle.open(entry, "w", force_zip64=True) as target:
                    shutil.copyfileobj(source, target)
    else:
        with output.open("wb") as raw, gzip.GzipFile(fileobj=raw, mode="wb", filename="", mtime=0) as compressed:
            with tarfile.open(fileobj=compressed, mode="w|", format=tarfile.PAX_FORMAT) as bundle:
                for name, path, executable in files:
                    entry = tarfile.TarInfo(name)
                    entry.size = path.stat().st_size
                    entry.mode = 0o755 if executable else 0o644
                    with path.open("rb") as source:
                        bundle.addfile(entry, source)


def publish_file(source, destination):
    if destination.is_symlink() or (destination.exists() and not destination.is_file()):
        raise ValueError("Refusing to replace nonregular output: " + str(destination))
    source.replace(destination)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("build", "brokers", "bundle", "release", "clean"))
    parser.add_argument("--version", default=os.environ.get("VERSION", "dev"))
    args = parser.parse_args()
    version = args.version
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,63}", version) or ".." in version:
        parser.error("version must contain 1-64 safe ASCII characters without '..'")
    if DIST.is_symlink():
        raise ValueError("Refusing symlink output directory")
    if args.command == "clean":
        # Never recurse through dist or delete unrelated user files.
        for name in ("systems-console", "systems-console.exe"):
            path = DIST / name
            if path.is_file() and not path.is_symlink():
                path.unlink()
        return
    if run(GO, "env", "GOVERSION", capture=True).strip() != GO_VERSION:
        raise ValueError("Use exactly " + GO_VERSION + "; automatic toolchain downloads are disabled")
    DIST.mkdir(exist_ok=True)
    host = (run(GO, "env", "GOHOSTOS", capture=True).strip(),
            run(GO, "env", "GOHOSTARCH", capture=True).strip())
    if host not in TARGETS:
        raise ValueError("Unsupported host target: " + "/".join(host))
    with tempfile.TemporaryDirectory(prefix=".console-package-", dir=DIST) as temporary:
        stage = Path(temporary)
        if args.command == "build":
            graph(ROOT)
            output = stage / binary_name(host[0])
            build(ROOT, "./cmd/systems-console", output, host)
            publish_file(output, DIST / output.name)
            return
        broker_source = brokers(stage)
        if args.command == "brokers":
            destination = DIST / "brokers"
            if destination.is_symlink() or (destination.exists() and not destination.is_dir()):
                raise ValueError("Refusing non-directory broker output")
            destination.mkdir(exist_ok=True)
            for output in sorted((stage / "brokers").iterdir(),
                                 key=lambda path: (path.name == "manifest.json", path.name)):
                publish_file(output, destination / output.name)
            print("Built " + str(destination))
            return
        sources = compliance(stage, broker_source, version)
        common = list(tree_files(stage / "brokers", "brokers"))
        common += list(tree_files(stage / "licenses", "licenses"))
        common += [("LICENSE", ROOT / "LICENSE", False),
                   ("docs/packaging.md", ROOT / "docs/packaging.md", False)]
        outputs = []
        targets = TARGETS if args.command == "release" else (host,)
        for target in targets:
            system, arch = target
            executable = stage / ("console-" + system + "-" + arch)
            build(ROOT, "./cmd/systems-console", executable, target)
            extension = ".zip" if system == "windows" else ".tar.gz"
            name = "systems-console_{}_{}_{}{}".format(version, system, arch, extension)
            output = stage / name
            archive(output, common + [(binary_name(system), executable, True)])
            outputs.append(output)
        source_output = stage / ("systems-console_" + version + "_dependency-sources.tar.gz")
        archive(source_output, sources + list(tree_files(stage / "licenses", "licenses")))
        outputs.append(source_output)
        checksums = stage / ("systems-console_" + version + "_SHA256SUMS")
        checksums.write_text("".join(digest(path) + "  " + path.name + "\n" for path in outputs), encoding="utf-8")
        outputs.append(checksums)
        for output in outputs:
            publish_file(output, DIST / output.name)
            print("Built " + str(DIST / output.name))


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, subprocess.CalledProcessError) as error:
        print("Packaging failed: " + str(error), file=sys.stderr)
        sys.exit(1)
