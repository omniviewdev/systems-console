<p align="center">
  <img src="docs/assets/logo.svg" width="224" alt="Systems Console's little terminal lookout, connected to three system nodes." />
</p>

<h1 align="center">Systems Console</h1>

<p align="center">
  <strong>A clear view of a machine. No permanent houseguest.</strong>
</p>

<p align="center">
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.4-00ADD8?style=flat-square" alt="Go 1.27.4" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-8C79B6?style=flat-square" alt="MIT license" /></a>
  <a href="https://github.com/omniviewdev/systems-broker/blob/main/docs/protocol.md"><img src="https://img.shields.io/badge/data-native%20%2B%20typed-368D7C?style=flat-square" alt="Native data over a typed protocol" /></a>
  <a href="#project-status"><img src="https://img.shields.io/badge/status-private%20integration-D79B45?style=flat-square" alt="Private integration" /></a>
</p>

Systems Console is a keyboard-first systems explorer for your terminal. Pick a local machine or an SSH host, inspect its processes and resources, and browse only the files you explicitly allow.

It uses [Systems Broker](https://github.com/omniviewdev/systems-broker): a short-lived native helper that runs for your connection. There is no background service to install, no web dashboard to stand up, and no `ps` table to reverse-engineer.

**MIT-licensed and free to use.** The console and broker repositories are currently private, so source builds require authorized access to both. No hosted service is required to run the software.

## Contents

- [See it work](#see-it-work)
- [Why this approach?](#why-this-approach)
- [A small investigation, end to end](#a-small-investigation-end-to-end)
- [What you can see](#what-you-can-see)
- [Quick start](#quick-start)
- [How the connection works](#how-the-connection-works)
- [Trust and authority](#trust-and-authority)
- [Where the edges are](#where-the-edges-are)
- [Project status](#project-status)
- [Go deeper](#go-deeper)

## See it work

<p align="center">
  <img src="docs/assets/demo.gif" width="960" alt="The real console connected over SSH to Ubuntu: process forest, explicitly granted file root and text/hex preview, systemd inspection, dpkg inventory, capabilities, help, and view palette." />
</p>

A real, non-root Ubuntu arm64 SSH session: caller-visible processes, bounded file previews, systemd state, and all **663 dpkg packages**. Native partial coverage stays visible. The recording ends with the actual `Ctrl+C` shutdown returning to the shell; no dashboard frames or records are mocked.

This walkthrough observes the demo service; it does not restart it. The separate native SDK action proof is recorded in the [acceptance ledger](docs/acceptance.md). Reproduce the capture with the reviewed [recording tape](docs/demo.tape) and [capture runner](scripts/capture-demo.sh), using an isolated target and private profile. The runner documents its pinned VHS and recording prerequisites.

## Why this approach?

SSH gets you to a machine. Getting trustworthy, structured answers is another job.

- **Less baggage than a persistent agent.** The broker starts when you connect and stops when the session ends. No daemon enrollment, separate listening port, or always-on collector is required.
- **Better facts than shell scraping.** Processes, counters, identities, and supported services come from native OS interfaces. Typed records preserve identity, missing fields, partial coverage, and native errors instead of guessing from formatted output.
- **A useful place to look around.** One terminal gives you a process forest, host metrics, constrained file browsing, and focused native views. You do not need to remember which command exposes which fact on each platform.
- **A deliberate boundary around changes.** Inspection is the starting point. Reading file contents, sending process signals, and controlling exact service units require separate launch grants and native permission.

This is for interactive investigations, not unattended monitoring. A persistent agent is still the better fit for continuous fleet collection, durable history, and alerts while nobody is connected.

## A small investigation, end to end

1. **Pick a target.** Start with a saved profile, a supported literal alias from your SSH config, or an explicit local connection. The picker reads configuration; it does not probe your hosts.
2. **Establish trust.** Authenticate normally and verify host keys. An unknown key needs a separate, explicit fingerprint decision; a changed or revoked key stops the connection.
3. **Look around.** Start at Overview, follow a process through its parent tree, or inspect a native socket. Use `1`–`9` to change views and `Ctrl+K` to find one by name.
4. **Open only what you granted.** Files begins at named native roots, not `/` or your home directory. A metadata grant does not permit a content preview.
5. **Act only when intended.** A granted process signal or exact systemd action still needs its own confirmation. Submission is not the same as completion.
6. **Leave cleanly.** `Ctrl+C` closes streams and the owned broker. Remote deployment cleanup is best effort, not a guarantee after a host crash or forced kill.

Press `?` for help. Search, forms, and confirmations receive typing before global navigation; `Ctrl+C` remains the emergency exit. The [usage guide](docs/usage.md) lists the actual keys and examples.

## What you can see

| View | What it is good for |
| --- | --- |
| **Overview** | Host and memory metrics, per-CPU counters, mounts, and disk activity. |
| **Processes** | A lifetime-aware process forest, contextual search, collapsed branches, and explicit selected-process detail. |
| **Files** | Native-order directory pages, exact-name navigation, selected metadata, and separately authorized text/hex file ranges. |
| **Services** | Loaded systemd services on Linux; native read-only SCM observations on Windows. Exact-unit actions currently target Linux systemd only. |
| **Packages** | Offline dpkg status inventory, preserving versions, architectures, residual configuration, and broken states. No package transactions. |
| **Network** | Interfaces and sockets; routes and neighbors where the native provider supports them. |
| **Identity** | Local users, groups, and the broker's effective security context. |
| **Capabilities** | What this host can actually provide, why something is unavailable, and the typed field schema. |
| **Diagnostics** | Broker health, bounded retained diagnostic history, and trace-access capability information. No active tracing policy is exposed. |

Availability depends on the OS, account, kernel, namespace, and native facility. A blank table is not automatically a healthy empty machine. The console keeps unavailable, stale, incomplete, and lost-data states visible.

The terminal UI uses **Bubble Tea v2.1.1**, **Bubbles v2.2.1**, and **Lip Gloss v2.1.0**. Large tables deliberately format visible rows rather than eagerly constructing every row; [the design research](docs/research.md) explains that choice.

## Quick start

### Run an offline bundle

Use a bundle produced by your trusted build process. Extract the console for your client OS and architecture, keeping the complete `brokers/` directory beside the executable, with `brokers/manifest.json` left in place. From that extracted directory:

```sh
./systems-console --local
```

This launches a real local broker with **no filesystem roots, no process-control permission, and no service-control permission**. To choose an SSH target instead:

```sh
./systems-console
```

Select a supported SSH alias, or press `a` to add a manual profile. The broker runs as the authenticated account, without `sudo` or automatic elevation.

To browse one directory's names and metadata locally:

```sh
./systems-console --local --root "workspace=$PWD"
```

Add `--read-content` only when you intend to allow bounded regular-file previews within **every** root supplied on that command line:

```sh
./systems-console --local --root "workspace=$PWD" --read-content
```

Windows uses `systems-console.exe` and native paths. Runtime loading does not download or build a missing broker. See [offline paths, bundle contents, and integrity limits](docs/packaging.md#offline-execution-and-explicit-paths).

### Build from source

Use **Go 1.27.4**, Python 3.10+, Bash, Make, and authorized access to the private console and broker repositories. From this checkout:

```sh
make build brokers
./dist/systems-console --local
```

The build produces the console, six native broker targets, and their manifest. Make disables the neighboring Go workspace and automatic toolchain downloads. A cold module cache can still require authorized network access; [offline development](docs/packaging.md#toolchain-and-checks) explains how to prepare it.

Useful explicit entry points:

```sh
./dist/systems-console --config /absolute/private/config.json
./dist/systems-console --connect lab
./dist/systems-console --help
```

`--connect` accepts a saved profile ID/name or a supported literal SSH alias. There is no implicit target. For checks and distributable bundles:

```sh
make tools
make check
make bundle VERSION=v0.1.0
```

The version label above is an example packaging label, not a claim of a published console release. [Packaging](docs/packaging.md) documents all release targets and prerequisites.

## How the connection works

```mermaid
sequenceDiagram
    actor You
    participant Console as Your terminal · Console + SDK
    participant SSH as Target SSH server
    participant Broker as Session broker
    participant OS as Native OS interfaces
    You->>Console: Choose target and explicit launch grants
    Console->>SSH: Authenticate and verify host key at every hop
    Console->>SSH: Deploy matching broker from trusted local bundle
    SSH->>Broker: Launch without PTY, with separate grants
    Console->>Broker: Negotiate capabilities and open active view
    Broker->>OS: Read native structured facts
    OS-->>Broker: Values, identity, and coverage limits
    Broker-->>Console: Framed Protobuf: snapshot, then observed changes
    Console-->>You: Visible rows, freshness, and limitations
    You->>Console: Change view or disconnect
    Console->>Broker: Cancel stream or close owned session
    Broker-->>SSH: Exit; deployment cleanup is best effort
```

Local mode starts the same broker as a child process and skips SSH deployment. The SSH launcher may use platform deployment scripts; the **system data** does not come from parsing shell-command output. The broker is not an interactive shell or a general remote-command API.

## Trust and authority

**SSH access is not an all-purpose broker grant.** These permissions are independent:

| Permission | Default | What an explicit grant adds |
| --- | --- | --- |
| Native observation | Subject to native availability and permission | Host, process, network, identity, and supported service/package facts. |
| Filesystem roots | None | Names and metadata beneath named native directories. |
| File contents | Denied | Bounded regular-file ranges within the specific granted root. |
| Process control | Off | Lifetime-qualified process actions, still checked by the OS and confirmed in the UI. |
| Service control | None | Listed actions on exact, already-loaded systemd units in the system scope. |
| Tracing | No profile grant | Trace access is informational; the console does not activate a trace. |

Grants never elevate privileges. A service grant does not authorize signaling its main PID; process control does not authorize service jobs. File grants do not inherit from SSH access, artifact locations, or the broker's temporary directory.

Host-key verification stays on. Supported keys, certificates, agents, password prompts, and MFA use the in-process SSH client. `ProxyJump` is bounded and verifies each hop independently. This is a **constrained OpenSSH-config reader, not full OpenSSH**: command-based proxying, `Match exec`, connection sharing, forwarding, and unsupported security-affecting settings do not silently run or fall back to a shell. Use an explicit profile when your config cannot be imported faithfully.

Keep the bundle, profile directory, credentials, and known-host state under your control. Broker hashes detect changed bytes; **unsigned manifests and checksums do not establish publisher authenticity**. Never accept a host fingerprint merely because it appeared in a prompt. See [trust and safe profiles](docs/usage.md#ssh-authentication-and-trust).

## Where the edges are

- **Observation is not omniscience.** Polling can miss short-lived processes or sockets. CPU deltas need multiple samples. Unavailable fields are not measured zeroes.
- **History is not an archive.** It is bounded, in memory, and session-local. A delivery gap or new broker needs a fresh baseline.
- **Files stay bounded.** The console requests pages of at most 128 names and retains at most four pages, 512 rows, and 1 MiB of directory-entry data. One preview range is at most 32 KiB, or the broker's lower negotiated limit. Filters cover loaded names only.
- **Native order is not a snapshot.** Directory changes can cause repeated or missing entries. EOF means the iterator ended, not that the directory was captured atomically.
- **Rooted is not sandboxed.** Links/reparse points are not followed, but hard links, mounts, native providers, and privileged local changes remain security boundaries. macOS does not promise atomic regular-file-only opens under hostile device replacement. Reads can cause access-time or other native filesystem effects.
- **Cancellation has native limits.** Some filesystem calls can block in the kernel or provider. Work remains charged until it actually finishes; disconnect does not undo a submitted action.
- **No magic providers.** Default package inventory is Linux dpkg only. Native service actions are Linux systemd/system scope only. Unsupported platforms do not get shell substitutes.
- **No benchmark promises.** Visible-row rendering, bounded retention, and active-view subscriptions constrain work; they do not establish a measured console latency, memory ceiling, or fleet scale. New sessions also pay authentication and broker deployment costs.

Bundles target Linux, macOS, and Windows on amd64/arm64. Build availability and older broker telemetry evidence are not proof of this console's native runtime behavior. **Windows console integration remains unverified; Windows filesystem support is experimental and native-unverified.** The [platform matrix](docs/usage.md#platforms-and-native-providers) separates source availability from runtime acceptance.

## Project status

This is a private development integration, not a published stable release. Recorded verification includes `make check`, native Darwin/Linux arm64 race suites and zero-issue golden lint, Windows arm64 cross-platform analysis, and builds of all six target archives. An extracted Darwin arm64 bundle committed real host metrics, quit normally, and removed its staged broker. Native Linux broker SDK proof separately covers package paging, explicit filesystem authority, a real systemd restart, independent policy denials, and SSH cleanup.

The [acceptance ledger](docs/acceptance.md) separates those observed scenarios from untested platforms and workflows. **Hosted CI is configured, not claimed to have passed**; it requires an organization-approved read-only `SYSTEMS_BROKER_READ_TOKEN` for the private broker dependency. Windows native console execution and complete cross-platform acceptance are not claimed.

## Go deeper

- [Usage and key reference](docs/usage.md) — actual controls, safe profiles, separate grants, and provider limits.
- [Offline packaging and development](docs/packaging.md) — build commands, artifact paths, private dependency access, and unsigned release integrity.
- [UX and implementation research](docs/research.md) — what informed the interaction design, with sources and licensing boundaries.
- [Acceptance ledger](docs/acceptance.md) — source pins, observed checks, real runtime scenarios, and their limits.
- [Systems Broker architecture](https://github.com/omniviewdev/systems-broker/blob/main/docs/architecture.md) and [wire protocol](https://github.com/omniviewdev/systems-broker/blob/main/docs/protocol.md) — the API beneath the terminal.
- Broker contracts: [filesystem](https://github.com/omniviewdev/systems-broker/blob/main/docs/filesystem.md), [processes](https://github.com/omniviewdev/systems-broker/blob/main/docs/processes.md), [service control](https://github.com/omniviewdev/systems-broker/blob/main/docs/service-control.md), [packages](https://github.com/omniviewdev/systems-broker/blob/main/docs/packages.md), and [security](https://github.com/omniviewdev/systems-broker/blob/main/docs/security.md).

## License

[MIT](LICENSE). The little terminal lookout is original project artwork. Third-party libraries retain their own notices; release packaging preserves dependency attribution and source records.
