# Offline packaging and development

## Toolchain and checks

Use **Go 1.27.4**, Python 3.10 or newer, Bash, and Make. Builds set `GOWORK=off` and `GOTOOLCHAIN=local`; they never select a developer workspace or automatically install another Go toolchain. The existing golden `.golangci.yml` baseline remains unchanged. `scripts/tools.sh` installs exactly **golangci-lint v2.15.0** into a versioned `.tools/` path.

```sh
make tools
make fmt                  # Apply the existing formatters regularly while developing.
make lint                 # Run the unchanged golden baseline regularly.
make check                # Format diff, golden lint, race tests, packaging tests, native build.
make build                # dist/systems-console, or dist/systems-console.exe.
make brokers              # Six real broker binaries plus dist/brokers/manifest.json.
make bundle VERSION=v0.1.0 # Native console archive with all six remote broker targets.
make release VERSION=v0.1.0 # All six console archives and dependency-source archive.
```

These are explicit developer build commands. They may fetch pinned Go modules when the cache is incomplete. For an offline build, first populate both module graphs in a trusted connected build environment: run `go mod download` in this console repository, resolve the broker with `go list -mod=readonly -m -f '{{.Dir}}' github.com/omniviewdev/systems-broker`, then run `go mod download` in that returned module directory. Preserve the resulting Go module cache and install the pinned tools before disconnecting. Set `GOPROXY=off` and `GOSUMDB=off` in the disconnected build environment to forbid network fallback. Existing module checksums remain the integrity baseline; do not disable verification when initially populating the cache.

The console has no protobuf source. Buf format/lint/generated-code verification, broker race tests, and broker native acceptance remain checks of the **broker repository**, not fabricated console protobuf targets. Console CI runs format-diff, golden lint, race tests, packaging tests, and a native build on Linux, Darwin, and Windows. Cross-compilation does not establish native runtime coverage.

`make clean` removes only the two directly built console executable names. It deliberately preserves archives, broker artifacts, tools, recordings, and unrelated files under `dist/`. Each packaging invocation deletes only its own temporary staging directory. Rebuilding brokers replaces only the named new artifacts and metadata; older versioned broker binaries remain untouched. Remove obsolete archives or broker versions explicitly after confirming they are no longer needed.

## Pinned broker source and bundle contents

`scripts/package.py` resolves `github.com/omniviewdev/systems-broker` through `go list -mod=readonly -m -json all` and `go mod download -json MODULE@VERSION`. It builds `./cmd/broker` inside the exact downloaded module directory. Both the console graph and the broker's own graph reject **every module replacement**, including version-to-version replacements. There is no sibling checkout, `replace` directive, developer absolute path, release-download fallback, or fake executable.

Every broker builds with `CGO_ENABLED=0`, `-mod=readonly`, `-trimpath`, disabled VCS stamping, and fixed empty build IDs. Targets are:

- Linux: `amd64`, `arm64`.
- Darwin: `amd64`, `arm64`.
- Windows: `amd64`, `arm64`.

Each `systems-console_VERSION_OS_ARCH.tar.gz` (Windows: `.zip`) extracts into one directory containing:

```text
systems-console             # systems-console.exe on Windows
brokers/
  manifest.json
  module.json
  systems-broker_MODULEVERSION_linux_amd64
  systems-broker_MODULEVERSION_linux_arm64
  systems-broker_MODULEVERSION_darwin_amd64
  systems-broker_MODULEVERSION_darwin_arm64
  systems-broker_MODULEVERSION_windows_amd64.exe
  systems-broker_MODULEVERSION_windows_arm64.exe
LICENSE
licenses/
  modules.json
  go/
  modules/
  systems-broker/
docs/packaging.md
```

The manifest uses the pinned SDK's exact schema: `schema_version`, `artifacts`, artifact `name/platform/arch/version/sha256/size`, `protocol.min/max`, and `build.commit/time/go_version/cgo_enabled`. Protocol range is the current broker release contract, `1..1`. Metadata records the pinned broker module version and origin revision (or pseudo-version revision when an offline cache lacks origin metadata), the module's recorded release time, Go 1.27.4, and disabled CGO. A generated, temporary Go verifier invokes **that pinned SDK's `bootstrap.ParseManifest`** before publishing artifacts. No additional release fields enter its strict manifest schema. `brokers/module.json` separately retains Go module checksums and available origin metadata.

Archive entries sort by name and normalize timestamps, ownership, and permissions. Binary names and manifest metadata never use wall-clock build time. Rebuilding identical reviewed source with the same Go/Python toolchains and build environment produces normalized archives; cross-toolchain compressed-byte identity is not promised. Console archive labels identify the packaging version. Console runtime build metadata comes from Go's embedded module information; no unimplemented `main.version` linker variable is assumed.

Every binary archive includes the console MIT license, full dependency legal notices and attribution, Go notices, broker notices, and project BPF source/generation instructions. The BPF source uses its MIT license alternative; retained BSD-2-Clause attribution remains included. The separate `systems-console_VERSION_dependency-sources.tar.gz` includes complete, checksum-pinned module source ZIPs for both module graphs, including the broker, plus legal notices and module attribution. Preserve this companion asset with releases. Per-file dependency notices still apply; top-level MIT does not relicense dependencies.

## Offline execution and explicit paths

Extract one target archive into a private, operator-controlled directory. Keep `brokers/manifest.json` and the matching broker binaries next to the console executable. The console resolves these packaged artifacts without downloading or compiling anything. Missing artifacts produce an actionable error, not an automatic network fetch or build. All six broker targets ship in every console archive so one client can reach supported remote systems offline.

Run with an explicit private profile file:

```sh
./systems-console --config /absolute/private/config.json
```

Without `--config`, the path is `filepath.Join(os.UserConfigDir(), "systems-console", "config.json")`: normally `$HOME/.config/systems-console/config.json` on Linux, `$HOME/Library/Application Support/systems-console/config.json` on Darwin, and `%AppData%\systems-console\config.json` on Windows. An OS-specific user-config override can change that base directory. Missing profiles do not grant authority or create targets. Protect profile directories and credentials with owner-only Unix permissions or a private Windows DACL as required by the configuration store.

For an explicitly relocated bundle:

```sh
./systems-console --config /absolute/private/config.json \
  --artifacts /absolute/offline/brokers \
  --manifest /absolute/offline/brokers/manifest.json
```

Equivalent JSON fields are `artifact_dir` and `manifest`. `--broker /absolute/path/to/systems-broker` overrides the local executable; its JSON equivalent is `local_broker`, with per-profile `broker` available separately. Use absolute paths rather than relying on a working directory. `--ssh-config` selects an explicit SSH configuration; `--connect` selects a profile ID or supported SSH alias. `--local` selects the real local broker. Neither profiles nor deployment directories grant filesystem, process-control, or service-control authority. Configure those grants separately and narrowly. `--root ID=PATH`, `--read-content`, and `--process-control` require the explicit local launch semantics described by `--help`; no packaging command authorizes runtime mutations.

SSH target authentication and host-key trust remain explicit runtime concerns. An offline bundle is not permission to skip known-host verification or enroll an unknown key automatically. Do not ship private keys, credentials, host profiles, or known-host state inside release archives.

## CI private dependency access

GitHub-hosted runners do not start for a private repository. While this repository is private, `ci.yml` skips its hosted jobs and `private-linux.yml` runs the Linux x64 checks on the organization's self-hosted runner: dependency download, vet for Linux, macOS and Windows, lint and formatting for the three systems, `make test packaging-test` with the race detector, and `make build`. A condition in that workflow skips it for forks and for a public repository; it never builds a release. A condition in a file is not a barrier, because a pull request can change the file: before the repository becomes public, the runner group of the organization must refuse it, and `private-linux.yml` is deleted. Native macOS and Windows jobs run again once the repository is public.

Every workflow requires the repository secret **`SYSTEMS_BROKER_READ_TOKEN`**. Without it the checks fail with a message that names the secret; they are not skipped. Configure an organization-approved fine-grained token with **read-only Contents access to the private `omniviewdev/systems-broker` repository** and any required SSO authorization. The default console `GITHUB_TOKEN` does not automatically read another private repository. Do not grant write access or use an administrator's broad token.

Workflows use `GOPRIVATE=github.com/omniviewdev/*`, disable Git terminal prompts, and disable shared Go caches. On the self-hosted runner only the module download step sees the token: a Git credential helper reads it from that step's environment, nothing is written to the runner, and the Go caches live in the job's temporary directory. On hosted runners, `scripts/ci-auth.py` writes temporary runner-only HTTPS credentials without echoing the token or placing it in Git URLs. It refuses to replace existing credential files. An always-run cleanup removes only unchanged credential files created by that invocation. Fork pull requests without the secret cannot resolve the private dependency; do not weaken authentication or use `pull_request_target` to execute untrusted code with the token.

The manual **Build offline release bundles** workflow accepts a validated version label, runs console checks, builds all six consoles and brokers, then retains unsigned bundles and checksum records as workflow artifacts. It does not publish a release automatically.

## Integrity is not publisher authenticity

`systems-console_VERSION_SHA256SUMS` checks the produced archive bytes. The broker manifest checks the selected binary's SHA-256 and size locally and during transfer. Obtain the checksum record through an independently trusted channel before relying on it. An attacker who can replace both an unsigned artifact and its checksum can defeat that comparison.

**No trusted signing key is configured by this pipeline. Its artifacts and manifests are unsigned. Checksum integrity is not publisher authenticity.** Do not label them signed or verified releases. The SDK supports detached Ed25519 manifest authentication, but generating a new key during packaging or publishing a key beside untrusted artifacts would not establish publisher identity. Introduce signing only with a separately provisioned trusted release key, reviewed custody, and an independently distributed public key. No dummy signature or ad-hoc signing identity is generated here.

## Recording an actual demo

No tape or GIF is fabricated. When a reviewed tape that drives the real console and an isolated real broker target exists, install `ffmpeg` and `ttyd`, then run:

```sh
make build brokers
make demo DEMO_TAPE=/absolute/path/to/real-demo.tape
```

The runner installs exactly **VHS v0.10.0**, puts the built console on `PATH`, and invokes the supplied tape. VHS executes tape commands; inspect the tape first. Use disposable targets and fixture keys, wait for visible real states, and keep the tape and reproduction instructions with any generated recording. Protect recordings from credentials, private hosts, production data, and terminal prompts containing secrets. The tape controls its output path; packaging never invents a demo or deletes recordings.
