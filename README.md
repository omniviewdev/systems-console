<p align="center">
  <img src="docs/assets/logo.svg" width="200" alt="Systems Console's original little terminal lookout." />
</p>

<h1 align="center">Systems Console</h1>

<p align="center"><strong>A clear view of a machine. No permanent houseguest.</strong></p>

<p align="center">
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.4-00ADD8?style=flat-square" alt="Go 1.27.4" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-8C79B6?style=flat-square" alt="MIT license" /></a>
  <a href="https://github.com/omniviewdev/systems-broker/blob/main/docs/protocol.md"><img src="https://img.shields.io/badge/data-native%20%2B%20typed-368D7C?style=flat-square" alt="Native data over a typed protocol" /></a>
  <a href="#status"><img src="https://img.shields.io/badge/status-private%20integration-D79B45?style=flat-square" alt="Private integration" /></a>
</p>

A keyboard-first systems explorer for local machines and SSH hosts. Dense tables, focused inspectors, and native facts—not a wall of instructions.

[Systems Broker](https://github.com/omniviewdev/systems-broker) runs only for your connection. No permanent agent, extra listening service, or shell-table scraping is required. **MIT-licensed and free to use**; the console and broker repositories are currently private, so source builds require access to both.

[Demo](#see-it-work) · [Quick start](#quick-start) · [Workspace](#the-workspace) · [Architecture](#how-it-works) · [Safety](#trust-and-boundaries) · [Documentation](#go-deeper)

## See it work

<p align="center">
  <img src="docs/assets/demo.gif" width="960" alt="The real compact console over SSH: live CPU/memory histories, a process forest, bounded file preview, systemd inspection, and native dpkg inventory." />
</p>

A real, non-root Ubuntu arm64 SSH session: live CPU/memory histories, caller-visible processes, bounded file previews, systemd state, and all **663 installed dpkg packages**. Native limits stay visible; no history or workload is manufactured. The walkthrough inspects the service; it does not restart it.

[Recording tape](docs/demo.tape) · [Capture runner](scripts/capture-demo.sh) · [Acceptance evidence](docs/acceptance.md). Reproduction uses an explicit private binary/profile: `--proof`, visual review, `--record`, review, then `--promote`. The runner documents the pinned VHS and recording prerequisites.

## Quick start

### Offline bundle

Extract a trusted bundle for your client platform. Keep the complete `brokers/` directory beside the executable, including `brokers/manifest.json`.

```sh
./systems-console --local              # Home browsing and bounded read-only previews
./systems-console                      # Choose an SSH alias or saved target
```

In the picker, Enter connects and `a` adds a target. `--connect lab` selects a saved profile ID/name or supported literal SSH alias. Windows uses `systems-console.exe` and native paths.

Local mode grants **Home** by default, plus **Working directory** when launched outside Home. Both permit names, metadata, and bounded file previews—not writes, process signals, or service actions. Use `--local --no-filesystem` for observation without filesystem grants.

To replace those defaults with one local directory:

```sh
./systems-console --local --root "workspace=$PWD"
```

Explicit `--root` grants replace the defaults and permit names and metadata only. Add `--read-content` deliberately for bounded file previews; it applies to **every explicit root on that invocation**. `--no-filesystem` conflicts with `--root` and `--read-content`. SSH and saved-profile defaults remain unchanged: no filesystem grants are inferred. Runtime never downloads or builds a missing broker. See [offline packaging](docs/packaging.md) and [safe profiles](docs/usage.md#profiles-and-separate-grants).

### From source

Use **Go 1.27.4**, Python 3.10+, Bash, Make, and authorized access to both private repositories.

```sh
make build brokers
./dist/systems-console --local
```

Make disables neighboring Go workspaces and automatic toolchain downloads. A cold module cache can still need network access. [Development and packaging](docs/packaging.md) covers offline caches, `make check`, and `make bundle VERSION=v0.1.0`; that version label is an example, not a published release.

## The workspace

Three compact chrome rows leave room for the machine: target/status, view tabs, and a short footer. **`1`–`9`** changes views, **`Ctrl+H`** opens targets, **`Ctrl+K`** opens the palette, **`?`** opens a columned help modal, and **Esc** dismisses it. **`Ctrl+C`** exits. Help preserves the underlying view and pending search or confirmation.

| View | At a glance |
| --- | --- |
| **Overview** | Real CPU/memory history, per-core bars, host facts, mounts, and disk counters. |
| **Processes** | CPU/memory rankings or a lifetime-aware tree, with selected resource bars and real history. |
| **Files** | Name-sorted browsing, bounded text/hex preview, and separately granted native change hints with honest stale state. |
| **Services** | Native service state; macOS launchd labels and scopes; separately granted Linux systemd actions. |
| **Packages** | Offline dpkg/APK or Homebrew inventory, selected metadata, and typed provider/field coverage. |
| **Network** | Interfaces, routes, neighbors, and sockets where available. |
| **Identity** | Local users, groups, and effective credentials. |
| **Capabilities** | Available providers, typed fields, and native limitations. |
| **Diagnostics** | Broker health, retained diagnostic history, and informational trace access. |

Wide terminals put selection and detail side by side. At 80×24, panes keep compact tables and use drawers or focused inspectors where needed. In Processes, **`c`** ranks CPU, **`m`** ranks RSS, **`T`** toggles tree/global order, and **`p`** restores the PID tree. In Services, Enter inspects without taking list focus; Tab explicitly focuses details, and Esc returns. Partial, stale, denied, and gap states remain visible. The [usage guide](docs/usage.md) has exact controls and metric scales.

On macOS, Services observes readable launchd jobs in reported `system` and `user/<uid>` scopes; **launchd control is not implemented**. Packages reads native dpkg, root-layer APK, or Homebrew installed evidence without running package tools or Ruby. Press **`v`** for provider/field coverage; Enter inspects an installation or provider explicitly. Missing engine versions remain unknown. Package updates, repository catalogs, and vulnerability analysis remain future work. The recording above remains the Linux SSH demo.

Built with **Bubble Tea v2.1.1**, **Bubbles v2.2.1**, and **Lip Gloss v2.1.0**. Large tables format visible rows rather than constructing every loaded row; [research](docs/research.md) covers the layout references and rendering tradeoffs.

## How it works

SSH gets you onto a machine; native APIs provide structured facts. A session-owned broker avoids permanent-agent enrollment and command-output parsing. It is suited to interactive investigation—not unattended fleet collection, durable history, or alerts while disconnected.

```mermaid
sequenceDiagram
    actor You
    participant Console as Terminal + SDK
    participant SSH as Target SSH server
    participant Broker as Session broker
    participant OS as Native OS interfaces
    You->>Console: Choose target and separate launch grants
    Console->>SSH: Authenticate and verify every host key
    Console->>SSH: Deploy broker from trusted local bundle
    SSH->>Broker: Launch without PTY, with explicit grants
    Console->>Broker: Open the active view
    Broker->>OS: Collect native facts
    OS-->>Broker: Values, identity, and coverage
    Broker-->>Console: Typed snapshot and observed changes
    Console-->>You: Visible rows and honest status
    You->>Console: Switch view or disconnect
    Console->>Broker: Cancel stream or close session
    Broker-->>SSH: Exit; best-effort deployment cleanup
```

Local mode launches the same broker as a child process. SSH deployment can use reviewed platform scripts; system observations do not come from parsing their output. This is not an interactive shell or arbitrary command runner.

## Trust and boundaries

**Read-only is the starting point.** Explicit `--local` grants Home and, when needed, an external working directory for bounded read-only browsing. SSH access and saved profiles do not infer roots or content access. Names/metadata, file contents, lifetime-qualified process actions, and exact-unit service actions remain separate permissions. No mode implicitly grants mutations, process control, service control, or active tracing. Grants never elevate privileges; actions still need native authorization and explicit UI confirmation.

- **SSH trust stays strict.** Unknown keys need independently verified, explicit enrollment. Changed/revoked keys stop. Each jump is verified. The config reader supports a constrained subset—not full OpenSSH, command proxies, forwarding, or a shell fallback.
- **Files stay bounded.** Name order builds one immediate-directory SDK index before showing its first sorted page: at most 65,536 observations, 8 MiB of charged index storage, and a 10-second construction budget. A native call must still drain before cleanup finishes. **`S`** selects native streaming when an index is too large or unnecessary; limits never silently show a sorted prefix. The presentation window retains at most four pages, 512 rows, and 1 MiB of entry data, with up to 128 names per page. Preview ranges remain at most 32 KiB. No recursive scan, link/reparse traversal, watch, edit, or external previewer.
- **Native limits stay honest.** Polling misses events between samples; directory EOF is not a snapshot; history is bounded and session-local. Rooted lookup is not an OS sandbox. Hard links, mounts, hostile native providers, access-time effects, macOS device-open races, and blocking native calls remain relevant. Cancellation does not undo a submitted action.
- **Providers are specific.** Default package inventory is Linux dpkg or macOS Homebrew installed metadata; service mutation is Linux systemd/system scope only. Launchd scope is reported, never inferred as a GUI domain; an absent PID means unknown, not stopped. Windows console execution remains unverified, and Windows filesystem support is experimental and native-unverified.
- **Integrity is not identity.** Unsigned manifests/checksums do not authenticate a publisher. Keep bundles, profiles, credentials, and known-host state under trusted control. Cleanup is best effort; no console latency, memory, or fleet-scale guarantee is claimed.

Detailed [usage and security boundaries](docs/usage.md) explain grants, provider coverage, native errors, and resource ownership.

## Status

This is a private development integration, not a published stable release. The [acceptance ledger](docs/acceptance.md) records native and offline-bundle scenarios, checks, and their limits. Hosted CI is configured, not claimed to have passed; it requires an organization-approved read-only `SYSTEMS_BROKER_READ_TOKEN` for the private dependency. Cross-builds do not establish native acceptance.

## Go deeper

- [Usage](docs/usage.md): keys, compact layouts, safe profiles, and separate grants.
- [Packaging](docs/packaging.md): offline bundles, development commands, private access, unsigned integrity.
- [Research](docs/research.md): original implementation, visual references, and licensing boundaries.
- [Process monitor references](docs/research/process-monitor-ux.md): btop/ktop collection, resource scales, native permission limits, and visual design.
- [Acceptance](docs/acceptance.md): observed proof and remaining platform limits.
- Broker: [architecture](https://github.com/omniviewdev/systems-broker/blob/main/docs/architecture.md), [protocol](https://github.com/omniviewdev/systems-broker/blob/main/docs/protocol.md), [filesystem](https://github.com/omniviewdev/systems-broker/blob/main/docs/filesystem.md), [service control](https://github.com/omniviewdev/systems-broker/blob/main/docs/service-control.md), [packages](https://github.com/omniviewdev/systems-broker/blob/main/docs/packages.md), [security](https://github.com/omniviewdev/systems-broker/blob/main/docs/security.md).
- Management expansion: [Broker/SDK/frontend ownership](https://github.com/omniviewdev/systems-broker/blob/main/docs/server-management-architecture.md), [native roadmap and plans](https://github.com/omniviewdev/systems-broker/blob/main/docs/management-roadmap.md), and [sourced administration catalogue](https://github.com/omniviewdev/systems-broker/blob/main/docs/research/README.md). Catalogue, transaction, watch, edit and advisory proposals are not enabled Console capabilities.
- Delivered management milestones: [implementation progress](https://github.com/omniviewdev/systems-broker/blob/main/docs/implementation-progress.md). Selected package metadata uses the shared SDK; directory cursor lifetime lives in SDK rather than a duplicate TUI algorithm.

[MIT](LICENSE). Logo artwork is original. Third-party libraries retain their own notices; packaging preserves dependency attribution.
