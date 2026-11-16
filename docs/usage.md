# Using Systems Console

Systems Console inspects a local machine or an SSH target through a session-owned Systems Broker. The compact workspace puts tables and selected facts first; `?` opens the key reference instead of leaving a manual on every screen. Start with observation and grant additional authority only when needed.

This guide describes the current controls and source contracts. It is not a claim that every platform or workflow has passed native acceptance. The [acceptance ledger](acceptance.md) records observed checks and runtime scenarios; [platforms and native providers](#platforms-and-native-providers) distinguishes those results from source availability.

## Contents

- [Start a session](#start-a-session)
- [Navigation and focus](#navigation-and-focus)
- [The nine views](#the-nine-views)
- [Profiles and separate grants](#profiles-and-separate-grants)
- [SSH authentication and trust](#ssh-authentication-and-trust)
- [Platforms and native providers](#platforms-and-native-providers)
- [Freshness, loss, and resource limits](#freshness-loss-and-resource-limits)
- [Troubleshooting safely](#troubleshooting-safely)

## Start a session

Keep the trusted bundle's `brokers/` directory beside the console. A local connection launches a real native broker child; an SSH connection selects and transfers a broker from the local manifest. Neither mode downloads or compiles missing artifacts at runtime.

```sh
# Local observation with Home browsing and bounded read-only previews.
./systems-console --local

# Open the target picker.
./systems-console

# Select a saved profile ID/name or supported literal SSH alias.
./systems-console --connect lab

# Use an explicit private profile document and SSH config.
./systems-console --config /absolute/private/config.json \
  --ssh-config /absolute/private/ssh_config
```

Explicit `--local` grants **Home** for names, metadata, and bounded regular-file previews. If the working directory is outside Home, it also grants **Working directory**. These defaults do not authorize writes, process signals, service actions, or tracing. Use `--local --no-filesystem` to disable the default filesystem grants. Explicit `--root` grants replace them and are metadata-only unless combined with `--read-content`. SSH targets, saved profiles (including local profiles), and SDK authority defaults are unchanged; they do not acquire these CLI defaults.

Directory observation is independent: `--local --root "workspace=$PWD" --observe-metadata` permits native metadata observation for explicit roots only. In Files, `w` starts cheap hints; `W` explicitly starts bounded Live names. Neither starts merely because a grant exists. The flag requires explicit roots, conflicts with `--no-filesystem` and does not grant content reads. Saved roots use `observe_metadata`; the add-target form defaults it to no.

Windows uses `systems-console.exe` and native paths. Use an interactive terminal. Three root chrome rows leave a **78 × 21** pane body at **80 × 24**, or **118 × 37** at **120 × 40**. Panes adapt their inspectors to that space. Below 60 × 18, the root shows a size warning instead of hiding necessary interaction context.

`--version` prints embedded build information without opening the terminal. `--help` lists the current command-line flags. `--no-mouse` disables terminal mouse reporting. Any nonempty `NO_COLOR` disables color; status text does not rely on color alone.

For source builds, run `make build brokers`, then use `./dist/systems-console`. The complete [packaging guide](packaging.md) covers private dependency access, offline caches, artifact relocation, release bundles, and checksum limitations.

## Navigation and focus

### Root controls

| Key | Action |
| --- | --- |
| `1`–`9` | Select Overview, Processes, Files, Services, Packages, Network, Identity, Capabilities, or Diagnostics. |
| `Ctrl+H` | Open the target picker and close the active pane's work. The broker connection remains owned until switching or quitting. |
| `Ctrl+K` | Open the view palette. Type a view name; use Up/Down or `Ctrl+P`/`Ctrl+N`, then Enter. Esc cancels. |
| `?` | Open centered, columned global and active-pane help over the live application. Esc or `?` dismisses it. |
| `Ctrl+C` | Quit, cancel owned work, and close the broker and SSH route. |
| `q` | Quit when no pane or modal captures that key. |

Focused searches, forms, authentication prompts, and confirmations keep their input ownership. Help suspends the current pane input without clearing it; Esc dismisses help before reaching that input. Help scrolls with arrows/Page Up/Page Down when needed. `Ctrl+C` remains global. Typing `q` into a search does not quit. Passive service inspection does not capture global view navigation.

### Shared table controls

Where a pane uses a table, Up/Down or `k`/`j` moves selection. Page Up/Page Down or `Ctrl+U`/`Ctrl+D` moves a page. Home/End or `g`/`G` moves to the first/last loaded row. Mouse wheel moves selection when enabled. A search or detail mode can give those keys a different local meaning.

Selection follows native resource identity, not a changing row number, including resource sorting and live process updates. Search filters loaded facts; it does not query unseen remote records. Ordinary inspectors stay compact. Processes, Services, and Packages expose technical source, coverage, identity, and limitation text through explicit `d` diagnostics.

Compact status does not mean complete coverage:

- **LIVE** describes current sampled observations, not an event-complete feed.
- **PARTIAL** means known incomplete native visibility or clipped retention.
- **STALE** means retained rows are not current.
- **GAP** means continuity was lost; a fresh baseline cannot recreate missed events.
- **COV?** means enumeration completeness was not reported.
- File **MORE** and **EOF** describe a live iterator, not an atomic snapshot.

Use explicit diagnostics or on-demand technical detail for supporting explanations, not the ordinary selected inspector. Unknown metrics use an unavailable marker rather than an invented measured zero. Native denials and unsupported providers remain distinct from empty success.

### Target picker and forms

- **Enter:** connect to the selected saved profile or SSH alias.
- **`a`:** add an SSH or local target.
- **`r`:** rescan the static SSH configuration. This does not probe host connectivity.
- **Esc:** cancel a pending connection, or return to the current connection when one exists.

The add-target form uses Tab/Shift+Tab, Up/Down, or Enter to move between fields. `Ctrl+S` saves; Enter on the last field also saves. Esc cancels. The form starts with file-content and process-control permissions set to `no`.

The form supports one native filesystem root and one exact systemd/system unit with explicit actions. Use the profile document for multiple roots, multiple units, certificates, trust files, or other supported connection fields. Saving stores paths and policy, not private-key contents or authentication secrets. Existing private-directory requirements still apply.

## The nine views

### 1 · Overview

Use Tab/Shift+Tab to cycle **Summary**, **CPUs**, **Mounts**, and **Disks**. `/` searches loaded rows, `r` or `Ctrl+R` refreshes, Enter toggles technical detail and coverage, and `[`/`]` scrolls that detail. Esc clears the loaded-row search; Enter finishes typing a search.

Summary places a full-width CPU panel with real utilization history and per-core bars above Memory and compact Host/Load facts. At 80 × 24, Host and Load share one lower card; at 120 × 40, they use separate tight cards beside Memory. Default Host facts are hostname, OS/architecture, kernel, and uptime. Swap occupies one compact row. Enter exposes technical identity, source, delivery, sequence, observation time, and coverage rather than ordinary chrome.

Some wire scalars do not distinguish unreported zero from measured zero. Read the interpretation and limitation text rather than treating every zero as a measurement. Native clock skew can also affect displayed age.

CPU and memory charts each retain at most **120 real samples**, using actual broker observation timestamps and lazily allocated Overview-only storage. They add no polling, RPC, or subscription. The initial CPU delta is undefined, not zero. Gaps, invalid native values, and source/session/subscription changes reset affected history. No history is prefilled, and nothing is extrapolated before the first observation or after the latest.

CPU percentages need consecutive valid counters; load averages are not percentages. Mount observations grant no file-browsing authority. Disk counters marked `Σ` are cumulative, not per-second rates.

### 2 · Processes

The process view builds the whole committed caller-scoped forest, not just the current screen. Verified parent lifetime references form edges; missing or ambiguous parents remain roots. Cycles and incomplete identity are disclosed instead of inventing ancestry. A process's PID alone does not identify its lifetime.

At 80 × 24, the default is one dense forest table; Enter opens a full-width resource inspector. Wider panes put the selected inspector beside the table and scale it with the available space. Columns prioritize PID and process name, then state, CPU%, and RSS; smaller widths drop lower-priority columns. Total is known only for complete committed caller-scoped enumeration; loaded and shown counts remain separate. Moving selection never requests sensitive enrichment.

| Key | Action |
| --- | --- |
| `/` | Search name, PID, user ID, or state. Matches keep their verified ancestors visible and reveal matching collapsed paths. |
| Enter | Request explicit detail for the selected lifetime; retain the compact visual inspector. |
| `c` / `m` | Rank all matching processes by CPU / RSS, highest first. |
| `N` | Rank names globally, ascending. |
| `s` | Reverse the current ordering; unavailable metrics remain last. |
| `T` | Toggle global ranking / tree with roots and siblings sorted by their own value. |
| `p` | Restore the ascending PID tree. |
| Space | Fold/unfold a branch in tree mode. |
| `d` | Toggle technical diagnostics; Esc returns to the resource inspector. |
| `[` / `]` | Scroll selected technical detail. |
| `r` | Resynchronize from a new baseline. |
| Esc | Leave diagnostics first; otherwise clear an active filter or close detail. |
| `t` | Request a TERM confirmation, if separately authorized. |
| `K` | Request a KILL confirmation, if separately authorized. |

Enter in search mode keeps the filter and stops typing; Esc clears it. The table formats visible rows, while collapse and selection track stable process identities.

CPU% is **100 × logical cores used**: one fully used logical core is 100%, and multithreaded work may exceed 100%. Broker derives requested portable rates from consecutive native cumulative counters and monotonic native-read timestamps. The first sample, reset, missing counter, or discontinuity remains unknown. macOS restricts task metrics for protected or other-user processes; the console does not elevate privileges or turn denials into zero.

RSS is native resident bytes, not macOS Activity Monitor's physical footprint and not a percentage of host memory. The inspector retains at most **60 numeric samples for the selected verified lifetime**, not process snapshots or a full-fleet history. Graphs show real observations only, with gaps for missing metrics. CPU axes expand above 100%; RSS scales against the selected observed peak. Sorting preserves selection identity; Home jumps to the highest-ranked row.

Selected detail explicitly asks for executable, arguments, cgroup, and cumulative read/write bytes. It does not collect environment variables. The preview is bounded, and inaccessible fields remain unavailable. Arguments can contain secrets despite terminal escaping; inspect disposable or appropriate targets, and do not assume screenshots or recordings are safe to share. Working directory, descriptor lists, and memory maps are not supplied by this process schema.

Process actions require all of the following: `process_control: true`, an available native control capability, a current committed baseline, a qualified selected lifetime, and native permission. Type the **exact phrase shown** and press Enter to submit. Esc cancels before submission. TERM is signal 15; KILL is signal 9. The UI does not infer permission from a service grant, act on PID alone, or retry an uncertain result automatically. A successful signal request does not prove that the process exited.

### 3 · Files

Files starts at the broker's **granted roots**, not an unrestricted file picker or an inferred remote home. Explicit `--local` supplies Home and, when outside Home, Working directory with bounded read-only previews. Saved profiles and SSH targets use only their configured roots. A root permits names and metadata; file bytes also need `read_content: true` and native read support.

At 80 × 24, the directory sits beside selected metadata or an explicitly opened preview. At 120 × 40, a Locations sidebar joins them. Root names use the operator's root ID, with `home` shown as Home and `working-directory` as Working directory. Below 68 pane columns, detail stacks when height permits or collapses in smaller space. Breadcrumbs and loaded counts retain MORE/EOF and stale/gap status. Root generations and weak revisions are available through `i`, not permanent chrome.

The directory uses **Name** and **Size** columns. Compact glyphs distinguish directories, regular files, links, reparse points and special objects without requiring a Nerd Font. Glyphs never alter the native name, filter or selection identity. Inspectors separate muted left-hand labels from aligned values; expanded identity/coverage evidence stays behind `i`. Cached metadata and content retain explicit STALE warnings.

| Key | Action |
| --- | --- |
| Enter / Right / `l` | Select a root, open a native directory, or explicitly preview a regular file. |
| Left / `h` / Backspace / `u` | Go to the native parent; never escape a granted root. |
| `o` | Return to the root picker. |
| `n` | Load the next page in the selected Name or Native order. |
| `S` | Toggle Name / Native browsing; from Live, explicitly exit into actual Native streaming. |
| `r` | Rediscover roots or restart ordinary browsing. Restart a Live baseline only while its source is active. |
| `w` | Start/stop cheap native hints; from Live, stop scans and retain stale Name-ordered cached rows. |
| `W` | Explicitly start/stop bounded Live names; restart a stopped Live source. |
| `[` / `]`, Alt+Left / Alt+Right | Move through bounded target history. This reopens targets, not cached cursors. |
| `/` | Filter **loaded names only**. Enter accepts; Esc restores the previous filter; `Ctrl+U` clears typing. |
| `i` | Toggle metadata and coverage detail. |
| `x` | Toggle the current preview between escaped text and hex. |
| `<` / `>` | Request the preceding/following bounded file range. |
| `Ctrl+Up` / `Ctrl+Down` | Scroll within the current preview. |
| `Ctrl+PageUp` / `Ctrl+PageDown` | Scroll a page within the current preview. |
| Esc | Close explicit detail first, then leave preview/filter/root-return state as applicable. |

Names remain lossless native components: POSIX bytes or Windows UTF-16LE. Escaped display text never becomes a lookup path. Links and Windows reparse points are shown but not traversed. Devices, sockets, FIFOs, and other special objects do not become file previews.

The default **Name** view uses the shared SDK to enumerate one immediate directory completely before returning its first globally ordered page. Known directories come first, followed by natural case-insensitive names (`file2` before `file10`); raw native bytes break ties. The index caps observations at **65,536**, conservatively charged storage at **8 MiB**, and construction at **10 seconds**. Native calls must drain before cancellation releases ownership. A limit or error discards the partial index and offers **`S` Native** mode; it never silently presents a sorted prefix. The index is a live observation, not an atomic snapshot or a recursive scan.

Both modes present up to **128 names per page** and retain at most **four pages, 512 rows, and 1 MiB** of entry data in the visible window. The separate Name index exists only while its directory owner lives. Lower negotiated limits still apply. Old presentation pages are evicted; history stores up to 64 targets, not live iterators or file bytes. Use `r` to restart. There is no recursive search/watch, edit, upload/download API or external preview tool.

Only the selection receives an explicit metadata request. A preview holds one range of at most **32 KiB**, or the broker's lower limit, and reports offset, returned byte count, and observed EOF. Before/after revision information is weak change evidence, not a content hash or immutable snapshot. Selection changes and pane close clear retained preview bytes.

With explicit `observe_metadata` authority, `w` attaches one native immediate-directory source. **OBSERVING** acknowledges attachment, not a fresh baseline. **CHANGED** preserves old rows, selected metadata and preview bytes as **STALE**, abandons pending work and blocks further paging/content inspection until explicit `r`. Refresh retains the observation and compares a shared SDK checkpoint; later hints mark the result changed again. Name mode explicitly rebuilds its bounded index, while Native mode reloads lazy pages. Watch start and dirty notification never trigger a scan or stat/content read.

Native loss or a selected ancestor moving ends observation as **STOPPED / STALE**. `r` can reread names but never restarts the source; explicit `w` is required. Navigation and pane/session close stop observation rather than silently following moved-out directories or reattaching elsewhere. Linux inotify and macOS kqueue advertise partial native coverage, not complete child-content history. At most two sources and 32 relative components are admitted; Windows observation is unsupported. See the [native observation contract](https://github.com/omniviewdev/systems-broker/blob/main/docs/filesystem-observation.md).

`W` explicitly admits a shared SDK Live view of **at most 512 names and 512 KiB charged state**, with natural directory-first order. Broker reserves native work and membership; SDK validates staged intervals and exposes only complete commits. The Console does not reconstruct wire transactions or collect native facts. The header separates RECONCILED, STALE, LIMIT and STOPPED. Counts describe interval observations, not an event audit.

Live updates can insert/remove names while preserving exact-name selection. A commit never freshens previously inspected metadata or cached content; explicitly inspect/read again. Removing the selected name clears its owned bytes. Every removal needs native held-parent no-follow absence evidence; incomplete scans and permission failures do not become empty success. A state-byte limit can trigger before 512 names.

`r` explicitly starts a new baseline only for an active Live source. Once stopped, use `W`; `r` does not reattach it. `S` returns to real Native pages. `w` switches to cheap hints without scanning and leaves cached rows stale until explicit refresh. Ordinary idle cursors expire after 30 seconds; refresh/navigation releases an already absent owner idempotently and joins any actual native close still running.

Native work remains finite: two passes share the original cycle budget, with fixed native-hint coalescing rather than polling or endless retry. Sustained churn can stop convergence visibly. Windows observation, content streams, edits and history replay remain unsupported.

Directory EOF means a live iterator reached its end. Concurrent changes can cause missing, repeated, or stale names; the view is not an atomic directory snapshot. A root confines lookup names, not data provenance: hard links and mounts can expose data with other names. This is not an OS sandbox. On macOS, regular-file checks do not promise atomic regular-only opens during hostile device substitution. Reads can update access times or cause native provider effects. Some kernel/provider calls can outlive request cancellation; native resource ownership remains charged until actual completion. See the broker's [filesystem contract](https://github.com/omniviewdev/systems-broker/blob/main/docs/filesystem.md).

### 4 · Services

This view observes native services, not shell-command output. Linux lists loaded system-manager `.service` units over systemd D-Bus; unloaded unit files and user managers are excluded. macOS observes readable launchd jobs through the public `SMCopyAllJobDictionaries` API. Windows supports readable local SCM services, excluding drivers.

Scope comes from typed `Service.scope`: `system` for Linux systemd, `local` for Windows SCM, and reported `system` or `user/<uid>` for launchd. Identical launchd labels in different scopes remain distinct. The console never infers a GUI domain or fills an unknown scope from a label.

The compact Service/State/Substate/PID table stays visible with its selected inspector: beside it at 120 × 40, or in a bottom drawer at 80 × 24. Launchd instead shows Label/State/Scope/PID. Enter opens received launchd details without requesting control inspection. **Launchd control is not implemented**; action keys do not submit requests. A known positive PID means observed running; zero or absent PID means unknown, not stopped. Last-exit status is historical, not current health or state.

Launchd's public API is deprecated and its dictionaries are unstable. Readable system/caller-user scopes are incomplete host coverage, not all launchd domains or installed definitions. Native calls have no native timeout; cancellation cannot interrupt them, and worker/resource ownership remains charged until cleanup. Returned Core Foundation array allocation occurs before the broker can bound decoded records. The toolbar retains LIVE/STALE/PARTIAL/GAP status; `d` opens source and coverage diagnostics.

| Key | Action |
| --- | --- |
| `/` | Filter received service observations, including reported launchd scope. Enter or Esc ends typing. |
| Enter | Inspect the selected service without taking list focus; no action is submitted. |
| Tab | Explicitly focus details; Tab or Esc returns directly to the list. |
| `d` | Toggle separate diagnostics for coverage, source, limitations, manager generation, and full last-operation evidence; no remote read. |
| `R`, `Ctrl+R`, F5 | Refresh observations. |
| `s` / `x` | Request start / stop for supported, separately granted systemd units only. |
| `r` / `l` | Request restart / unit reload for supported, separately granted systemd units only. **Lowercase `r` is not refresh.** |
| Esc | Return to the list and invalidate inspection, or cancel confirmation. |

Arrows keep selecting units after Enter. Only explicitly focused detail uses navigation keys for scrolling; its exit cue stays visible while loading. Numeric view switching and global help remain available in passive inspection and diagnostics. Search and action confirmation still capture input. Ordinary detail contains compact native facts. Launchd shows sampled state, PID, label, and reported scope, without inventing systemd dependencies or control grants. Supported control inspection adds verified state, load/PID, manager/scope, dependency counts, description, and granted actions. `d` reveals supporting diagnostics without granting authority. A displayed main PID never authorizes process control.

For supported systemd units, the action workflow is deliberate:

1. Press Enter to inspect the exact unit.
2. Request one of its explicitly granted actions.
3. The console reinspects the unit and manager generation before opening confirmation.
4. Read the complete target. Scroll with Down/Page Down when the confirmation is taller than the pane.
5. Press `y` to submit once. `n` or Esc cancels. Enter alone does not approve a service action.

Control currently supports **Linux systemd, system scope, already-loaded canonical units only**. An alias does not broaden an exact-name grant. Reload means the unit's reload operation, not manager reload or daemon re-execution. The broker uses fixed native job mode `fail`; it does not run `systemctl`, `sudo`, or a command string, load arbitrary unit files, or request interactive native authorization.

Broker policy and native systemd permission are both required. The result distinguishes submission, native job identity, outcome, and observed state. A queued job is not completion. Timeout, cancellation, or disconnect can leave the outcome unknown after effects occurred. There is no automatic retry or rollback. Inspect the unit again before making another deliberate request. See [native service control](https://github.com/omniviewdev/systems-broker/blob/main/docs/service-control.md).

### 5 · Packages

Packages reads installed metadata offline: Linux dpkg status, APK root-layer installed text, or macOS Homebrew formula and cask records. It does not run `apt`, `dpkg`, `apk`, `brew`, Ruby, or another package-manager executable, query repositories, refresh indexes, elevate privileges, or perform transactions.

A count/status strip sits above the Package/Version/Arch/State table. Wide pane bodies (at least 110 columns) show a selected sidebar automatically; at 80 × 24, Enter opens a full-width detail drawer. Ordinary detail contains name, version, any reported architecture, and native state. Broker-reported native kind supplies formula/cask classification; the console never parses installation IDs for it. Dpkg adds relevant non-default desired/error state; no dpkg state is invented for Homebrew. READING/PARTIAL/STALE states stay visible.

- `/` searches loaded name, version, architecture, installation state, provider, scope, native ID, selection/error state, and state class.
- Enter explicitly inspects the selected installation with one SDK GET for bounded metadata and description, then opens or focuses its detail. Moving rows does not request enrichment. Esc, Enter, or `q` closes detail; Esc in the list clears the filter.
- `r` explicitly rereads the native database, including from detail mode.
- `d` toggles a separate full-width Diagnostics drawer at either size, exposing provider, native identity/revision, coverage, age, errors, and limitations without a new read. Esc, Enter, or `q` closes it.
- Detail uses Up/Down or `j`/`k`, Page Up/Page Down or `Ctrl+U`/`Ctrl+D`, and Home/End.
- Enter accepts search typing; Esc restores the previous query; `Ctrl+U` clears typing.
- `v` opens the explicit provider browser without changing inventory, filter or selected installation. Enter shows compact field/support columns, installed format, native read status, engine evidence and bounds. `d` toggles technical provenance, selectors and coverage notes. `r` refreshes only the active view. `v` or Esc restores inventory. Read-only provider fields and diagnostics leave global view navigation and help available; arrows/page keys scroll locally. No selected-package enrichment or discovery runs just from moving inventory rows.

On Linux, provider is `dpkg`, scope is `system`, and the default database is `/var/lib/dpkg/status`. Versions such as `2:1.4.0-3ubuntu2` and multiarch rows remain separate. Residual `config-files`, broken states, held selections, and error flags are not all “installed.” The status file excludes pending update fragments, other databases, containers, unmanaged software, and payload contents.

When the default dpkg database is absent, Linux selects APK `/lib/apk/db/installed`, scope `system:layer:0`. Denial, malformed dpkg evidence or an unexpected object type never selects another provider. This APK adapter reads unversioned installed text for the root layer only; it does not invent a current engine version, world/solver reason, repository state or alternate-layer coverage. Selected metadata may include native license, origin, build time, source commit, installed size in bytes, and explicit broken-files/scripts/xattrs flags. Missing values remain unknown, and recorded false/zero remain distinct.

On macOS, provider is `homebrew`, scope is `prefix:<absolute-prefix>`, and native IDs are `formula/<name>/<version>` or stable `cask/<token>` with a separate version field. Every installed keg revision remains distinct; formula and cask records never merge by display name. Discovery checks standard prefixes, an absolute `HOMEBREW_PREFIX`, and safe PATH entries without executing a program. It reads installed receipts and cask metadata directly, with bounded files, records, and traversal. A legacy Ruby cask definition is only a presence marker; it is never executed. Architecture appears only when supplied by a receipt, never guessed from the host. Installed metadata does not prove that payload files exist or work, and this is not Apple installer-receipt or whole-host inventory.

The console follows bounded list continuations and retains at most **65,536 entries, 256 pages, and 8 MiB** of encoded inventory. Inventory never starts a package watch or requests enrichment. Selected inspection may show recorded homepage, source, maintainer/section, approximate dpkg size, Homebrew request/dependency flags, installation time, tap and recorded manager version when present. Missing evidence, explicit false and zero remain distinct; an absent cask receipt does not become fabricated metadata. Description and metadata use only bounded native installed evidence, not package-manager execution. Selection, filter removal, refresh, close and host changes cancel/invalidate old inspection so late replies cannot replace current detail. Diagnostics retain source/coverage/limitations separately. A provider or revision change while paging becomes an explicit partial read, not a silently coherent replacement.

A missing readable installed database or Homebrew installation can report unsupported or incomplete coverage; inspect the provider browser and diagnostics. Provider support, read status and field support are separate facts. Per-prefix Homebrew provider scopes are opaque; exact `provider_instance_id` joins do not replace existing installation IDs or legacy scopes. There is no RPM or Windows package fallback. Profiles have **no package-write grant or package-database-path option**. Explicit offline files and provider selection remain broker embedding options, not Console flags. Updates, repository catalogs, dependency resolution and vulnerability analysis remain unimplemented. This inventory is not an SBOM, integrity check, upgrade advisor, or whole-host coverage proof. See [package inventory](https://github.com/omniviewdev/systems-broker/blob/main/docs/packages.md).

### 6 · Network

Tab/Shift+Tab cycles **Interfaces**, **Routes**, **Neighbors**, and **Sockets**. `/`, `r`/`Ctrl+R`, Enter, Esc, and `[`/`]` behave as in Overview. Framed tables keep optional technical detail below at 80 × 24 or beside the list at 120 × 40.

Native sources include Linux netlink/SOCK_DIAG, Darwin routing/sysctl and accessible libproc socket data, and Windows IP Helper/socket tables. Actual capability and coverage govern what appears. Administrative interface state is not proof of connectivity. Cumulative counters are not rates; socket ownership and namespace visibility can be incomplete. Polling may miss short-lived sockets. This pane does not capture packets, change routes, run reachability probes, or claim that an empty socket table proves no connections exist.

### 7 · Identity

Tab/Shift+Tab cycles **Users**, **Groups**, and **Context**. The shared observation keys and optional technical-detail splits apply.

These are bounded local-account and effective-credential observations, not a directory-wide identity audit. Native providers use local Linux account sources, Darwin account/credential interfaces, and Windows SID/token and account APIs. Effective context describes the broker's current identity and accessible groups; it is not an elevation promise. No password hashes or authentication secrets belong in these rows.

### 8 · Capabilities

Tab/Shift+Tab cycles **Probes**, **Fields**, and **Runtime**. Select a probe before moving to Fields to inspect its typed payload schema. Enter opens details, including supported operations, source, privilege/dependency reasons, and limitations. The shared observation keys apply.

Compiled support is not runtime availability. A probe can be unavailable because of policy, OS support, missing native facilities, namespace restrictions, or native permission. Field presence also matters: an optional absent value differs from zero, while some ordinary scalars cannot express that distinction. Runtime metadata describes the negotiated source and coverage; it is not a synthetic all-green compatibility report.

### 9 · Diagnostics

Tab/Shift+Tab cycles **Health**, **History**, and **Trace**. The shared observation keys apply.

- **Health** reports broker runtime/collection facts such as goroutines, heap, allocations, GC, and available native RSS. It is not a health check for every application on the host.
- **History** reads broker-retained **diagnostic batches**, not process/file/service action history or a system audit log. Open Health first to obtain a committed, source-qualified token. The console requests retained history without starting collection, from the beginning of that source, and loads at most 128 batches or 1 MiB. An evicted baseline or real resynchronization requirement is shown rather than skipped. History is bounded, in memory, and lost with the broker session.
- **Trace** is capability inventory only. The console's profiles contain **no explicit tracing grant**, so it does not request lifecycle events or activate eBPF, Endpoint Security, or ETW. A capability is not operator consent. No events are fabricated when access is unavailable.

## Profiles and separate grants

### Store profiles privately

`--config` selects a JSON document. Without it, the console uses the OS user-config directory plus `systems-console/config.json`, normally:

| Client OS | Normal default |
| --- | --- |
| Linux | `$HOME/.config/systems-console/config.json` |
| macOS | `$HOME/Library/Application Support/systems-console/config.json` |
| Windows | `%AppData%\systems-console\config.json` |

An OS user-config override can change the base directory. A missing file returns local defaults; it does not create a target or grant authority. The add-target form saves to this document.

Use a private operator-owned directory and regular file. On Unix, owner-only directory/file permissions such as `0700`/`0600` are appropriate; macOS ACLs also matter. On Windows, use a private owner-controlled DACL. The store rejects unsafe ownership/access and symlink/device profile files rather than silently repairing permissions. Protect credentials and trust state separately. Do not place secrets in the profile, shell arguments, or recordings.

The document uses **schema version 1** and exact lowercase **snake_case** field names. Duplicate members, unknown fields, case variants, noncanonical keys, and trailing JSON are rejected. JSON comments are not supported. Omitted presentation fields retain defaults; `version` must be explicit.

### Start with no extra authority

This complete profile document adds a local observation-only target with **no filesystem grants**. Unlike explicit `--local`, connecting to this saved target does not add Home or Working directory:

```json
{
  "version": 1,
  "theme": "auto",
  "mouse": true,
  "servers": [
    {
      "id": "local-readonly",
      "name": "Local inspection",
      "local": true,
      "filesystem_roots": [],
      "service_grants": [],
      "process_control": false
    }
  ]
}
```

Connect with:

```sh
./systems-console --config /absolute/private/config.json \
  --connect local-readonly
```

`theme` accepts `auto`, `dark`, or `light`. `mouse` controls terminal mouse reporting. `ssh_config` chooses the static SSH source. `artifact_dir` and `manifest` relocate trusted broker artifacts. `local_broker` overrides the local executable; a local server's `broker` overrides it for that target. **`broker` is not a remote executable-path override**: SSH profiles use the manifest/artifact directory. See [explicit bundle paths](packaging.md#offline-execution-and-explicit-paths).

### Add a manual SSH target with metadata only

This complete Linux-client example names public connection information, not credentials. Replace the example paths and deliberately nonresolving `.invalid` hostname with your own values. The filesystem path is interpreted on the **broker host**; identity and known-host paths are on the **client**.

```json
{
  "version": 1,
  "servers": [
    {
      "id": "lab",
      "name": "Disposable Linux lab",
      "host": "lab.example.invalid",
      "user": "operator",
      "port": 22,
      "local": false,
      "identity_files": ["/home/operator/.ssh/id_ed25519"],
      "identities_only": true,
      "known_hosts_files": ["/home/operator/.ssh/known_hosts"],
      "filesystem_roots": [
        {
          "id": "lab-data",
          "path": "/srv/console-lab",
          "read_content": false
        }
      ],
      "service_grants": [],
      "process_control": false
    }
  ]
}
```

The root grants names and metadata, not file bytes. No home directory, deployment directory, working directory, drive, or `/` grant is inferred. Each root has an independent `read_content` boolean; at most eight roots can be granted. Native path validity and native permissions are checked on connection.

Other supported server fields include `certificate_files`, `host_key_alias`, `agent_socket`, and `proxy_jump`. `proxy_jump` holds supported hop references, not shell commands. A manual target must specify an SSH user and nonzero port; it does not merge an arbitrary matching OpenSSH profile into its fields.

### Deliberately enable content and control

The following **complete local Linux example changes authority**. Use only a disposable machine, a narrow data root, and an already-loaded expendable unit whose effects you understand. It is not the recommended default.

```json
{
  "version": 1,
  "servers": [
    {
      "id": "local-lab-control",
      "name": "Disposable local control lab",
      "local": true,
      "filesystem_roots": [
        {
          "id": "lab-data",
          "path": "/srv/console-lab",
          "read_content": true
        }
      ],
      "service_grants": [
        {
          "manager": "systemd",
          "scope": "system",
          "units": ["systems-console-demo.service"],
          "actions": ["restart"]
        }
      ],
      "process_control": true
    }
  ]
}
```

These fields authorize different operations:

- `filesystem_roots` authorizes contained names and metadata. `read_content: true` additionally authorizes bounded regular-file ranges in that root.
- `service_grants` uses exact `systemd`/`system`, exact canonical unit names, and lowercase action strings: `start`, `stop`, `restart`, `reload`. No glob or implicit unit is allowed. The console maps these strings to the broker's typed policy; do not paste the broker's encoded/numeric launch-policy envelope into this file.
- `process_control: true` authorizes lifetime-qualified process actions subject to native capability and permission. It is a session-wide boolean, **not** a per-process allowlist. It does not authorize arbitrary commands.

Remove any grant you do not need. A service action still requires an exact fresh inspection and confirmation. A process action still requires the shown exact phrase. Neither elevates privileges, and neither implies the other. Changing the file affects a new connection; it does not broaden an already-launched broker's authority.

Command-line filesystem/process grants are deliberately local-only:

```sh
# Default Home previews, plus Working directory when outside Home.
./systems-console --local

# Observation without default filesystem grants.
./systems-console --local --no-filesystem

# Replace defaults: names and metadata in this explicit root only.
./systems-console --local --root "workspace=$PWD"

# Explicit content access within every root on this invocation.
./systems-console --local --root "workspace=$PWD" --read-content

# Separately enable local process actions. Native checks and UI confirmation remain.
./systems-console --local --process-control
```

Repeat `--root ID=PATH` for additional roots, up to eight total. Any explicit root replaces the Home/Working directory defaults. Without explicit roots, `--local` already enables bounded previews for its default roots. With explicit roots, `--read-content` enables previews in **all** those roots; otherwise they are metadata-only. `--no-filesystem` conflicts with both `--root` and `--read-content`. `--root`, `--read-content`, `--no-filesystem`, and `--process-control` require explicit `--local`; they cannot grant a selected SSH or saved target authority. `--local` and `--connect` are mutually exclusive. Use a saved profile for service grants or remote grants. There is no package mutation grant.

## SSH authentication and trust

### Supported authentication

The in-process SSH client supports explicit private keys and certificates, usable identities from a local agent, `IdentitiesOnly` filtering, encrypted-key passphrase prompts, passwords, and keyboard-interactive challenges such as MFA. Prompts stay inside the terminal UI; passwords, passphrases, and challenge answers are not saved in profiles. Esc cancels an authentication prompt.

Local authority files, trust stores, and agent endpoints must satisfy the platform's ownership/access checks. Refusal is a safety boundary, not an invitation to make credentials broadly readable. Hardware security-key private files and external key-provider programs are unsupported; usable keys already loaded in an agent can still work. Agent forwarding is not enabled.

Omitted identity lists use supported normal defaults. Explicit `identity_files: []` means no identity files, rather than “try defaults.” `certificate_files` is separate. `agent_socket: "none"` explicitly disables the agent; an empty socket setting selects the normal default. A literal `none` identity/certificate setting means no file, not a filename. Do not rely on an empty value to cancel an explicit disable.

### Verify every host key

All configured known-host files participate in verification. `host_key_alias` consistently selects the trust name when configured. Certificate authorities, principals, revocation, and host certificates use the underlying Go SSH/known-host semantics; this is not a claim of full OpenSSH feature parity.

For an unknown key, the console shows the host, algorithm, fingerprint, and permitted enrollment path. Verify the fingerprint through an independently trusted channel **before** pressing `y`. `n` or Esc rejects. A key that changed or was revoked cannot be replaced or accepted through this prompt. If no safe enrollment path exists, configure trust explicitly instead of weakening verification. Once a trust write is committed, exiting does not promise to roll it back.

Strict checking cannot be disabled. `StrictHostKeyChecking` imports only `yes` or `ask`; `no` and `accept-new` are not silent shortcuts. Disabling both user and global known-host databases is rejected. A broker bundle hash does not authenticate an SSH host.

### A constrained config reader, not OpenSSH

Discovery reads the selected config and bounded ordered `Include` files. It lists literal aliases, preserves source/line information, and never runs commands, resolves DNS, or attempts host connections just to populate the picker. Host patterns/defaults and statically supported Match conditions can contribute to a selected literal alias; potentially matching conditions that cannot be evaluated safely produce an incompatibility error.

Supported selected semantics include hostname/user/port, identity and certificate files, identity-agent selection, identities-only, known-host files, host-key aliases, strict host-key checking, and bounded `ProxyJump`. Native `ProxyJump` supports at most **four hops**, with authentication and host verification for each hop and the target. A config field accepting more references does not raise that session limit.

Relative Includes use the user's `.ssh` directory, or `/etc/ssh` when the selected root file is exactly `/etc/ssh/ssh_config`; they do **not** become relative to every included file. Use explicit absolute paths when that distinction matters.

Unsupported security-affecting settings fail visibly. There is no `ProxyCommand`, `KnownHostsCommand`, `Match exec`, shell transport fallback, connection sharing, agent forwarding, port forwarding, external provider invocation, or background host probe. A matching unsupported directive is not silently ignored. Create a narrow manual profile when the imported configuration cannot be represented faithfully; do not remove protective SSH settings simply to suppress an error.

The broker launcher may use reviewed platform scripts to deploy and start the executable. That deployment mechanism is separate from native collection: the console does not scrape human-facing `ps`, `systemctl`, package-manager, or networking tables for its system data.

## Platforms and native providers

The bundle target set is **Linux, Darwin/macOS, and Windows, each on amd64 and arm64**. That describes build output, not six-platform console acceptance.

| Area | Linux source provider | macOS source provider | Windows source provider |
| --- | --- | --- | --- |
| Processes | procfs lifetime records; native pidfd-based actions when available | sysctl/libproc process observations | Native process creation identity and process APIs |
| Host/mount/disk | Native procfs/syscall-backed counters and statistics | Native sysctl/Mach/filesystem/disk interfaces | Native system, volume, and disk APIs |
| Network | Interface APIs, route netlink, SOCK_DIAG | Interfaces, routing sysctl, accessible libproc sockets | IP Helper, interfaces, routes/neighbors, socket tables |
| Identity | Local account files and effective credentials | Native account and credential interfaces | Local accounts, SIDs, and effective token |
| Service observation | Loaded systemd system-bus `.service` units; typed `system` scope | Readable launchd jobs; reported typed `system` or `user/<uid>` scopes; deprecated public API | Readable local SCM services; typed `local` scope; drivers excluded |
| Service control | Exact already-loaded systemd/system units, separate grants | Launchd control not implemented | Unsupported |
| Packages | Offline dpkg status database | Offline Homebrew formula kegs and casks, prefix-scoped and version-qualified | Default unsupported |
| Files | Held native roots and separately authorized regular-file ranges | Held native roots and compatible nonblocking regular-file checks | Experimental handle-relative implementation; native acceptance unavailable |
| Active tracing in this console | No profile policy; not started | Not started | Not started |

Current acceptance boundaries:

- Earlier broker telemetry native results belong to their exact broker revisions and workloads. They do not prove the current console or newer filesystem/service/package features.
- The newer broker filesystem slice has Linux arm64 and macOS arm64 native evidence. Its Windows implementation remains **experimental and native-unverified**; other architectures do not inherit arm64 proof.
- **Windows console integration is unverified.** A cross-build, a workflow definition, or an older broker-only native run is not a Windows console pass.
- Current native Linux broker SDK proof covers 663 dpkg entries across three pages, one explicit filesystem root, a real systemd restart reported as `SUBMITTED` / `SUCCEEDED` / `done`, a native other-unit denial, an independent broker-policy denial, and remote SSH cleanup observed at 353 ms. These are backend SDK observations, not a terminal-UI visual or native frontend pass, and the cleanup timing is not a guarantee.
- Native macOS broker observations returned 1,033 launchd jobs (465 `system`, 568 `user/501`, 574 positive PIDs) and 439 versioned Homebrew records (426 formula kegs, 13 casks) on one host. These are single-host observations, not complete-host coverage, performance benchmarks, or a terminal-UI acceptance claim.
- Recorded console verification includes `make check`, native Darwin arm64 and Linux arm64 race suites with zero-issue golden lint, Windows arm64 cross-platform golden analysis, six built target archives, and a real extracted Darwin arm64 archive session that committed native host metrics, quit, and removed its staged broker. Other archive targets were built, not runtime-tested. See the [acceptance ledger](acceptance.md) for the exact scope.
- Hosted CI is configured, not claimed to have passed. It needs an organization-approved read-only `SYSTEMS_BROKER_READ_TOKEN` for the private broker dependency. These private development artifacts are not a claim of a public stable release.

For current source-pinned broker evidence and native caveats, see [platform support](https://github.com/omniviewdev/systems-broker/blob/main/docs/platform-support.md). On a real target, inspect Capabilities and each pane's source/coverage text rather than assuming the source matrix guarantees availability.

## Freshness, loss, and resource limits

Only the active pane owns its active observations. Switching views closes its streams/cursors and invalidates stale replies. Host changes use separate session generations, so a late response cannot become current data for a different session.

Filesystem directory tokens now belong to the shared SDK `FilesystemDirectory`, not a second frontend cursor algorithm. Navigation abandons admission immediately, then joins cleanup under the pane's existing RPC gate using the live session context. The SDK retains no pages; the console's bounded loaded window and target-only history remain presentation state. This change does not grant watches, edits or content access.

Watches begin with a committed snapshot and then apply observed full-record changes. Sampling is not a complete event feed. Gaps, loss, partial enumeration, stale data, and required resynchronization stay visible. An automatically acquired fresh baseline restores a view, not the events missed before it. Manual `r`/refresh bindings provide an explicit reread where supported.

The observation panes bound retained records to 8,192 and encoded data to 8 MiB, with additional per-record/field bounds. Packages, Files, Processes, and diagnostic history have their own ownership and limits; those limits are not a total process RSS guarantee. The process forest covers the committed input, while only visible rows are formatted. Expanding a tree or searching loaded data can still cost work proportional to the loaded dataset.

The broker adds its own page, snapshot, worker, subscription, journal, response-byte, and native-resource bounds. Lower negotiated bounds win. Defaults and detailed tradeoffs belong in the broker's [runtime](https://github.com/omniviewdev/systems-broker/blob/main/docs/runtime.md), [performance](https://github.com/omniviewdev/systems-broker/blob/main/docs/performance.md), and [history](https://github.com/omniviewdev/systems-broker/blob/main/docs/history.md) references. Broker benchmarks are not console benchmarks. No console latency, CPU, memory, or fleet-scale guarantee is made here.

Closing a session cancels owned work and closes the broker, authentication resources, and jump route. Remote deployment cleanup is best effort. Forced termination, host failure, or blocked native work can prevent prompt or complete cleanup. Cancellation does not undo already-submitted service jobs or process signals.

## Troubleshooting safely

| What you see | What to do |
| --- | --- |
| Missing broker or manifest | Keep `brokers/` beside the executable, or set trusted `--artifacts`/`--manifest` paths. Build/package explicitly; runtime will not fetch one. |
| Unsafe profile, credential, trust file, or agent endpoint | Correct ownership and access using your platform's security tools. Do not disable checks or make secrets public. |
| SSH incompatibility with source/line | Read the selected directive. Use a manual profile for supported semantics; no shell fallback exists. |
| Unknown host key | Verify the fingerprint independently, then make the explicit trust decision. Never treat the prompt itself as proof. |
| Changed/revoked host key | Stop and investigate out of band. The UI does not replace it. |
| No file roots | SSH and saved profiles require configured grants. Explicit `--local` supplies Home/Working directory unless replaced by `--root` or disabled by `--no-filesystem`. Reconnect after changing grants. |
| File preview denied | Check the root's `read_content` grant, native support, and permission. Default `--local` roots permit previews; explicit `--root` needs `--read-content`. Metadata alone does not grant bytes. |
| MORE or restart-required file state | Use `n` for the next page or `r` for an explicit restart. Loaded filtering does not inspect unseen names. |
| Service action unavailable | Launchd control is not implemented. For systemd, Enter to inspect the exact unit, then check separate action grants and native permission. Never substitute a main-PID signal. |
| Service outcome unknown | Do not automatically retry. Inspect native state again; the first submission may already have had effects. |
| Unsupported package inventory | Check Linux dpkg database access or macOS Homebrew prefix discovery and metadata access. Missing providers do not trigger package-manager execution or another package backend. |
| History unavailable | Open Diagnostics Health first. Evicted source history still requires a new baseline, not reconstruction. |
| Trace access but no events | Expected: this console has no active tracing policy. Availability alone never starts collection. |
| Empty, partial, stale, or lost data | Inspect capabilities, source, age, limitations, and continuity. Refresh deliberately; do not infer healthy absence. |
| `RESOURCE_EXHAUSTED` on operation admission | The connection reserves receive-window and request bytes before admitting work. Close or consume owned operations; do not treat exhaustion as missing native data or silently retry. |
| Terminal size warning | Enlarge the terminal. Confirmations remain unavailable until their safety context can be shown. |

For design sources, see [research](research.md). For build commands, unsigned artifact integrity, and private-repository access, see [packaging](packaging.md).
