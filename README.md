<p align="center">
  <img src="docs/assets/logo.svg" width="200" alt="Systems Console's original little terminal lookout." />
</p>

<h1 align="center">Systems Console</h1>

<p align="center"><strong>A clear view of a machine. No permanent houseguest.</strong></p>

<p align="center">
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.4-00ADD8?style=flat-square" alt="Go 1.27.4" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-8C79B6?style=flat-square" alt="MIT license" /></a>
  <a href="https://github.com/omniviewdev/systems-broker/blob/main/docs/protocol.md"><img src="https://img.shields.io/badge/data-native%20%2B%20typed-368D7C?style=flat-square" alt="Native data over a typed protocol" /></a>
  <a href="#status"><img src="https://img.shields.io/badge/status-no%20release%20yet-D79B45?style=flat-square" alt="No release yet" /></a>
</p>

A keyboard-first systems explorer for local machines and SSH hosts. Dense tables, focused inspectors, and native facts—not a wall of instructions.

[Systems Broker](https://github.com/omniviewdev/systems-broker) runs only for your observation connection. No permanent agent, extra listening service, or shell-table scraping is required. Package changes are a separate, default-off path through an owner you deliberately start—not a service the console installs. **MIT-licensed and free to use.**

[Demo](#see-it-work) · [Quick start](#quick-start) · [Workspace](#the-workspace) · [Packages](#packages-browse-first-approve-explicitly) · [Architecture](#how-it-works) · [Safety](#trust-and-boundaries) · [Documentation](#go-deeper)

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
./systems-console --local                       # Observe; browse Home read-only
./systems-console --local --package-catalogue   # Also permit explicit public catalogue refresh
./systems-console                              # Choose an SSH alias or saved target
```

In the picker, Enter connects and `a` adds a target. `--connect lab` selects a saved profile ID/name or supported literal SSH alias. Windows uses `systems-console.exe` and native paths.

Local mode grants **Home** by default, plus **Working directory** when launched outside Home. Both permit names, metadata, and bounded file previews—not writes, process signals, or service actions. Use `--local --no-filesystem` for observation without filesystem grants.

To replace those defaults with one local directory:

```sh
./systems-console --local --root "workspace=$PWD"
```

Explicit `--root` grants replace the defaults and permit names and metadata only. Add `--read-content` deliberately for bounded file previews; it applies to **every explicit root on that invocation**. `--no-filesystem` conflicts with `--root` and `--read-content`. SSH and saved-profile defaults remain unchanged: no filesystem grants are inferred. Runtime never downloads or builds a missing broker. See [offline packaging](docs/packaging.md) and [safe profiles](docs/usage.md#profiles-and-separate-grants).

For the catalogue starter, press **`5`**, then **`m`** for Available. Choose **`f`**ormula or **`c`**ask and press **`r`** to fetch that official Homebrew source. Search and paging read the cache; opening the tab does not refresh it. This grant does not run Homebrew, permit upgrades, or start an owner.

### From source

Use **Go 1.27.4**, Python 3.10+, Bash, and Make. The broker is a public Go module; a cold module cache downloads it like any other dependency.

```sh
make build brokers
./dist/systems-console --local
```

Make disables neighboring Go workspaces and automatic toolchain downloads. A cold module cache can still need network access. [Pinned SDK and toolchain](docs/acceptance.md#source-and-toolchain) identifies this checkpoint; [development and packaging](docs/packaging.md) covers offline caches, `make check`, and `make bundle VERSION=v0.1.0`. That version label is an example, not a published release.

## The workspace

Three compact chrome rows leave room for the machine: target/status, view tabs, and a short footer. **`1`–`9`** changes views, **`Ctrl+H`** opens targets, **`Ctrl+K`** opens the palette, **`?`** opens a columned help modal, and **Esc** dismisses it. **`Ctrl+C`** exits. Help preserves the underlying view and pending search or confirmation.

| View | At a glance |
| --- | --- |
| **Overview** | Real CPU/memory history, per-core bars, host facts and clock, memory detail and reclaim, pressure, mounts, disk counters and queue depth, physical drives and enclosure slots, ZFS cache and pools, hardware sensors, and control groups. |
| **Processes** | CPU/memory rankings or a lifetime-aware tree, filtered by control group if you like, with selected resource bars and real history. |
| **Files** | Natural Name order, bounded text/hex previews, cheap native hints or explicitly bounded Live directory updates. |
| **Services** | Native service state; macOS launchd labels and scopes; separately granted Linux systemd actions. |
| **Packages** | Installed, Available, Updates, Jobs, and Providers; offline inventory first, separate grants for management. |
| **Network** | Interfaces with carrier, link errors, bonds, bridges and VLANs; routes, neighbors, and sockets where available. |
| **Identity** | Local users, groups, and effective credentials. |
| **Capabilities** | Available providers, typed fields, native limitations, and collection policies (load, watch, unload; needs a collection grant). |
| **Diagnostics** | Broker health, retained diagnostic history, and informational trace access. |

Wide terminals put selection and detail side by side. At 80×24, panes keep compact tables and use drawers or focused inspectors where needed. Aligned fact cards separate labels, values, and warnings; technical provenance stays behind **`d`**. Overview keeps its real CPU/memory meters, while Processes adds selected lifetime identity and resource history. **`c`** ranks CPU, **`m`** ranks RSS, **`T`** toggles tree/global order, and **`p`** restores the PID tree.

On a Proxmox or other Linux node, Overview reads what the host knows about its own health: memory beyond "used" (page cache, slab, dirty pages, OOM kills, reclaim), the ZFS ARC that `MemAvailable` leaves out and the state of each pool, temperatures, fans and voltages, link flaps and CRC errors, and the kernel clock. **Drives** maps physical drives to enclosure slots from sysfs only; read-only SES enclosure status is a separate grant the console never turns on by itself, and a slot without status says why. A newer tab on an older broker says `Not supported by this broker`; a host without ZFS or sensors says so too. None of these becomes a zero.

In Services, Enter inspects without taking list focus; Tab explicitly focuses details, and Esc returns. macOS launchd labels and reported scopes stay read-only: **launchd control is not implemented**. Partial, stale, denied, unknown, and gap states remain visible rather than becoming healthy-looking zeroes. The [usage guide](docs/usage.md) has exact controls and metric scales. The recording above remains the Linux SSH demo.

Built with **Bubble Tea v2.1.1**, **Bubbles v2.2.1**, and **Lip Gloss v2.1.0**. Large tables format visible rows rather than constructing every loaded row; [research](docs/research.md) covers the layout references and rendering tradeoffs.

## Packages: browse first, approve explicitly

Press **`5`** to open Packages. **Tab/Shift+Tab** cycles five focused views:

| Tab | What happens |
| --- | --- |
| **Installed** | Read dpkg/APK or Homebrew installed evidence without running package tools or Ruby. Enter requests selected metadata. |
| **Available** | Browse official Homebrew formula/cask metadata. Only `r` downloads; `/` searches cached snapshots. |
| **Updates** | Choose an exact native provider with Enter, then `r` explicitly runs its granted full-prefix query. Versions are native facts, not catalogue comparisons. |
| **Jobs** | Read retained owner receipts: phase, submission certainty, native result, and independent requested-target verification. |
| **Providers** | Inspect inventory support, field coverage, read status, and engine evidence. `v` opens it; `d` reveals provenance. |

<p align="center">
  <img src="docs/assets/package-updates.gif" width="782" alt="Actual owned Homebrew fixture: a native update candidate, an APPLYING job, then native exit 0 and VERIFIED with output loss and unknown continuing effects still visible." />
</p>

Real owned Homebrew fixture: **Updates → APPLYING → VERIFIED**. These are condensed captured stages—not a full workflow or timing record. Required full review and exact typed approval are omitted from this demo.

The full receipt retains **1.0.0 + 2.0.0** before, then **1.0.0 + 2.0.0 + 3.0.0** after. Exit **0** and complete drainage do not erase **1 B discarded/truncated** or **Effects unknown: true**. [Native evidence](docs/evidence/package-managed-native.json) · [Catalogue-only demo](docs/assets/package-catalog.gif) ([evidence](docs/evidence/package-catalogue-demo.json)).

```mermaid
flowchart LR
    Console[Console views] --> SDK[Shared typed SDK]
    SDK --> Broker[Transient Broker]
    Broker --> Read[Installed files / public catalogue cache]
    Broker -->|Explicit socket and grants| Owner[Operator-started owner]
    Owner -->|Explicit native query| Updates[Updates snapshot]
    Owner -->|Full review + exact typed approval| Worker[Independent typed worker]
    Worker --> Brew[Reviewed Homebrew]
    Worker --> Jobs[Retained Jobs receipts]
```

**Nothing starts an owner or upgrades a package automatically.** `--package-catalogue`, `--package-owner`, `--package-queries`, and `--package-upgrades` opt into separate roles under explicit `--local`; saved targets use their own grants. Native execution requires reviewed Homebrew core `1cd7b3e1341b257955f5d31106637d7696019129` and the owner's remaining code/configuration/trust checks. A matching digest is not support for an unknown interface; do not downgrade production Homebrew to match.

For an eligible exact formula, **`u`** opens the complete **native current-policy effect envelope**. Read every target and disclosure, then **`a`** opens the exact phrase prompt. Enter alone never applies. Approval is **not a frozen dependency/version plan** or a sandbox. **Casks remain read-only**, including `latest` and `auto_updates` cases.

Native writes can outlive the console. A lost acknowledgement means possible submission, not a failed update: use Jobs' read-only lookup, **never resubmit**. Native exit, target verification, and continuing-effect uncertainty stay separate. See [package workflows and keys](docs/usage.md#5--packages), [explicit grants](docs/usage.md#package-authority-opt-in-one-role-at-a-time), and the authoritative [Broker package-management contract](https://github.com/omniviewdev/systems-broker/blob/main/docs/package-management.md).

## How it works

SSH gets you onto a machine; native APIs provide structured facts. A session-owned broker avoids permanent-agent enrollment and command-output parsing. Ordinary sessions suit interactive investigation—not unattended fleet collection, durable telemetry history, or alerts while disconnected. The optional package owner retains operation receipts, not a fleet-monitoring history.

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

Local mode launches the same transient broker as a child process. SSH deployment can use reviewed platform scripts; system observations do not come from parsing their output. Neither path installs or starts the optional package owner. This is not an interactive shell or arbitrary command runner.

## Trust and boundaries

**Read-only is the starting point.** Explicit `--local` grants Home and, when needed, an external working directory for bounded read-only browsing. SSH access and saved profiles do not infer roots or content access. Names/metadata, file contents, lifetime-qualified process actions, exact-unit service actions, and package roles remain separate permissions. No mode implicitly grants mutations, process control, service control, native package queries, or active tracing. Grants never elevate privileges; actions still need native authorization and explicit UI confirmation.

- **SSH trust stays strict.** Unknown keys need independently verified, explicit enrollment. Changed/revoked keys stop. Each jump is verified. The config reader supports a constrained subset—not full OpenSSH, command proxies, forwarding, or a shell fallback.
- **Files stay bounded.** Ordinary Name order builds one SDK index: at most 65,536 observations, 8 MiB charged storage and ten seconds. **`S`** chooses actual Native streaming. With separate observation consent, **`w`** stays cheap and **`W`** explicitly tracks at most 512 names / 512 KiB state. Live commits preserve selection, not cached content freshness; limits retain stale rows rather than hiding a partial scan. The presentation window stays within 512 rows / 1 MiB, previews within 32 KiB. No recursion, edit or external previewer. See [Files controls](docs/usage.md#3--files).
- **Native limits stay honest.** Polling misses events between samples; directory EOF is not a snapshot; history is bounded and session-local. Rooted lookup is not an OS sandbox. Hard links, mounts, hostile native providers, access-time effects, macOS device-open races, and blocking native calls remain relevant. Cancellation does not undo a submitted action.
- **Providers are specific.** Linux inventory reads dpkg, or root-layer APK only when the dpkg database is absent; macOS reads Homebrew installed metadata. Public catalogues are not installation or upgrade authority. Native formula upgrades require an explicitly enrolled reviewed Homebrew and owner. Service mutation remains Linux systemd/system scope only. Launchd scope is reported, never inferred as a GUI domain; an absent PID means unknown, not stopped. Windows console execution remains unverified, and Windows filesystem support is experimental and native-unverified.
- **Integrity is not identity.** Unsigned manifests/checksums do not authenticate a publisher. Keep bundles, profiles, credentials, and known-host state under trusted control. Cleanup is best effort; no console latency, memory, or fleet-scale guarantee is claimed.

Detailed [usage and security boundaries](docs/usage.md) explain grants, provider coverage, native errors, and resource ownership. Report a vulnerability privately as the [security policy](SECURITY.md) describes, not in a public issue.

## Status

No release exists yet that you can install; build from source. The [acceptance ledger](docs/acceptance.md) records native and offline-bundle scenarios, checks, and their limits. [Hosted CI](docs/packaging.md#continuous-integration) runs the checks on Linux, macOS and Windows for every push and pull request and needs no secret. The newest changes were compiled and linted for macOS and Windows but not run there before hosted CI first passes on them. Cross-builds do not establish native acceptance.

Native package acceptance covers one owned macOS Homebrew formula, complete review at both terminal sizes, an actual typed Console upgrade, and SDK worker continuity across client closure and listener restart. An earlier indeterminate admission remains fenced and unchanged. This does not establish native Linux package execution, cask execution, another manager, or performance acceptance.

## Go deeper

- [Usage](docs/usage.md): keys, compact layouts, safe profiles, and separate grants.
- [Packaging](docs/packaging.md): offline bundles, development commands, CI, unsigned integrity.
- [Research](docs/research.md): original implementation, visual references, and licensing boundaries.
- [Process monitor references](docs/research/process-monitor-ux.md): btop/ktop collection, resource scales, native permission limits, and visual design.
- [Acceptance](docs/acceptance.md): observed proof and remaining platform limits.
- Broker: [architecture](https://github.com/omniviewdev/systems-broker/blob/main/docs/architecture.md), [protocol](https://github.com/omniviewdev/systems-broker/blob/main/docs/protocol.md), [probes and drive topology](https://github.com/omniviewdev/systems-broker/blob/main/docs/probes.md), [metrics](https://github.com/omniviewdev/systems-broker/blob/main/docs/metrics.md), [filesystem](https://github.com/omniviewdev/systems-broker/blob/main/docs/filesystem.md), [service control](https://github.com/omniviewdev/systems-broker/blob/main/docs/service-control.md), [installed packages](https://github.com/omniviewdev/systems-broker/blob/main/docs/packages.md), [package management](https://github.com/omniviewdev/systems-broker/blob/main/docs/package-management.md), [security](https://github.com/omniviewdev/systems-broker/blob/main/docs/security.md).
- Management expansion: [Broker/SDK/frontend ownership](https://github.com/omniviewdev/systems-broker/blob/main/docs/server-management-architecture.md), [native roadmap and plans](https://github.com/omniviewdev/systems-broker/blob/main/docs/management-roadmap.md), and [sourced administration catalogue](https://github.com/omniviewdev/systems-broker/blob/main/docs/research/README.md). These distinguish implemented source contracts from remaining acceptance and proposed edits/advisory workflows.
- Delivered management milestones: [implementation progress](https://github.com/omniviewdev/systems-broker/blob/main/docs/implementation-progress.md). Package inventory, catalogues, native update selection, proposals, and receipts use the shared SDK; native logic does not live in Tea models.

[MIT](LICENSE). Logo artwork is original. Third-party libraries retain their own notices; packaging preserves dependency attribution.
