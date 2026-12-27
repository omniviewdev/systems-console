# Using Systems Console

Systems Console inspects a local machine or an SSH target through a session-owned Systems Broker. The compact workspace puts tables and selected facts first; `?` opens the key reference instead of leaving a manual on every screen. Start with observation and grant additional authority only when needed. Optional package operations use a separately started durable owner; the console never installs or starts it.

This guide describes the current controls and source contracts. It is not a claim that every platform or workflow has passed native acceptance. The [acceptance ledger](acceptance.md) records observed checks and runtime scenarios; [platforms and native providers](#platforms-and-native-providers) distinguishes those results from source availability.

## Contents

- [Start a session](#start-a-session)
- [Navigation and focus](#navigation-and-focus)
- [The nine views](#the-nine-views)
- [Profiles and separate grants](#profiles-and-separate-grants)
- [Package authority](#package-authority-opt-in-one-role-at-a-time)
- [SSH authentication and trust](#ssh-authentication-and-trust)
- [Platforms and native providers](#platforms-and-native-providers)
- [Freshness, loss, and resource limits](#freshness-loss-and-resource-limits)
- [Troubleshooting safely](#troubleshooting-safely)

## Start a session

Keep the trusted bundle's `brokers/` directory beside the console. A local connection launches a real native broker child; an SSH connection selects and transfers a broker from the local manifest. Neither mode downloads or compiles missing artifacts at runtime.

```sh
# Local observation with Home browsing and bounded read-only previews.
./systems-console --local

# Also allow public Homebrew catalogue refresh; no native queries or upgrades.
./systems-console --local --package-catalogue

# Open the target picker.
./systems-console

# Select a saved profile ID/name or supported literal SSH alias.
./systems-console --connect lab

# Use an explicit private profile document and SSH config.
./systems-console --config /absolute/private/config.json \
  --ssh-config /absolute/private/ssh_config
```

Explicit `--local` grants **Home** for names, metadata, and bounded regular-file previews. If the working directory is outside Home, it also grants **Working directory**. These defaults do not authorize writes, process signals, service actions, native package queries, package upgrades, or tracing. Use `--local --no-filesystem` to disable the default filesystem grants. Explicit `--root` grants replace them and are metadata-only unless combined with `--read-content`. SSH targets, saved profiles (including local profiles), and SDK authority defaults are unchanged; they do not acquire these CLI defaults.

Directory observation is independent: `--local --root "workspace=$PWD" --observe-metadata` permits native metadata observation for explicit roots only. In Files, `w` starts cheap hints; `W` explicitly starts bounded Live names. Neither starts merely because a grant exists. The flag requires explicit roots, conflicts with `--no-filesystem` and does not grant content reads. Saved roots use `observe_metadata`; the add-target form defaults it to no.

For public package browsing, start with `--local --package-catalogue`, press `5`, then `m` for Available. Choose `f` for formulae or `c` for casks and press `r` to refresh that source. Without `r`, this view only reads its current Broker cache. No Homebrew executable, package owner, native update query, or upgrade starts from this grant.

Windows uses `systems-console.exe` and native paths. Use an interactive terminal. Three root chrome rows leave a **78 × 21** pane body at **80 × 24**, or **118 × 37** at **120 × 40**. Panes adapt their inspectors to that space. Below 60 × 18, the root shows a size warning instead of hiding necessary interaction context.

`--version` prints embedded build information without opening the terminal. `--help` lists the current command-line flags. `--no-mouse` disables terminal mouse reporting. Any nonempty `NO_COLOR` disables color; status text does not rely on color alone.

For source builds, run `make build brokers`, then use `./dist/systems-console`. The complete [packaging guide](packaging.md) covers offline caches, artifact relocation, release bundles, and checksum limitations.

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

Selection follows native resource identity, not a changing row number, including resource sorting and live process updates. Most searches filter loaded facts. Package Available/Updates searches read Broker-owned cached snapshots, including pages not loaded in the console; they never start a refresh. Ordinary inspectors use aligned description lists with distinct labels, values, and warnings. Overview, Network, Identity, Capabilities, Diagnostics, Processes, Services, and Packages keep technical source, coverage, identity, and limitation text behind explicit `d` diagnostics.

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

The add-target form uses Tab/Shift+Tab, Up/Down, or Enter to move between fields. `Ctrl+S` saves; Enter on the last field also saves. Esc cancels. The form starts with file-content and process-control permissions set to `no`; the observation grants above are configured in the profile document.

The form supports one native filesystem root and one exact systemd/system unit with explicit actions. Use the profile document for multiple roots, multiple units, certificates, trust files, or other supported connection fields. Saving stores paths and policy, not private-key contents or authentication secrets. Existing private-directory requirements still apply.

## The nine views

### 1 · Overview

Use Tab/Shift+Tab to cycle **Summary**, **CPUs**, **Memory**, **Pressure**, **Mounts**, **Disks**, **Drives**, **ZFS**, **Sensors**, and **Groups**. When the tabs do not fit the terminal, the tab row shows the ones around the active tab, with `‹` and `›` marking tabs to the left and right. `/` searches loaded rows, `r` or `Ctrl+R` refreshes, Enter toggles selected facts, and `d` toggles diagnostic context. `[`/`]` scrolls detail. Esc leaves diagnostics first, then closes selected detail, then clears the loaded-row search. Enter finishes typing a search.

Summary places a full-width CPU panel with real utilization history and per-core bars above Memory and compact Host/Load facts. At 80 × 24, Host and Load share one lower card; at 120 × 40, they use separate tight cards beside Memory. Default Host facts are hostname, OS/architecture, kernel, uptime, and clock synchronization. Swap occupies one compact row. `d` exposes technical identity, source, delivery, sequence, observation time, and coverage rather than ordinary chrome.

Some wire scalars do not distinguish unreported zero from measured zero. Read the interpretation and limitation text rather than treating every zero as a measurement. Native clock skew can also affect displayed age.

CPU and memory charts each retain at most **120 real samples**, using actual broker observation timestamps and lazily allocated Overview-only storage. They add no polling, RPC, or subscription. The initial CPU delta is undefined, not zero. Gaps, invalid native values, and source/session/subscription changes reset affected history. No history is prefilled, and nothing is extrapolated before the first observation or after the latest.

CPU percentages need consecutive valid counters; load averages are not percentages. Mount observations grant no file-browsing authority. Disk counters marked `Σ` are cumulative, not per-second rates.

The broker's newer host observations are read-only and need no extra launch grant. Every one keeps three states apart: a measured value (including a measured `0`), `unavailable (absent)` when the broker did not report it, and an unsupported or denied source. None is drawn as zero.

- **Pressure** lists memory pressure (the macOS level, or Linux PSI memory stall time `some`/`full`), host CPU pressure (Linux PSI `some` as 10 s / 60 s / 300 s percentages plus cumulative stall time; `full` is undefined for host CPU), and cumulative swap-in and swap-out bytes. Stall times and swap bytes are cumulative counters since boot, not rates. On Linux it also shows the memory, I/O and IRQ PSI files (IRQ from Linux 5.18, `full` only) and **Stall in interval**: the share of wall time stalled since the previous collection. Select a row and press `d` for its meaning.
- **Memory** (Linux) breaks memory down from `/proc/meminfo`: free, buffers, page cache, swap cache, dirty and writeback, anonymous, mapped, shared memory, reclaimable and unreclaimable slab, kernel stacks, page tables, unevictable, the commit limit and committed memory, transparent and preallocated huge pages. Below are the `/proc/vmstat` counters: OOM kills since boot and in the last interval (host and cgroup `memory.max` kills alike), major faults, swap in/out, background (kswapd) and direct reclaim, allocation stalls and refaults. Rates come from the broker SDK between two collections of the same boot; the first collection shows `sampling ?`, and a reset counter, another boot or an uncertain interval shows `no rate`, never `0`. An older broker or another platform shows `not reported`.
- **Summary** adds the kernel **clock**: synchronized or not, the leap-second state, the offset, maximum and estimated error the time daemon last handed the kernel, the frequency correction and the TAI offset. The values come from a read-only `adjtimex` call; an older broker or a failed read shows `not reported`.
- **CPUs** has a two-line topology header (logical CPUs, physical cores, performance levels) and, for the selected CPU, its package, die, cluster and core identifiers. A missing identifier shows `unknown`; it is not core `0`.
- **Groups** lists Linux cgroup v2 resource groups (containers, VMs, services) below a root you choose, and needs the console grant `resource_groups` (below). Press `o`, type a relative path such as `system.slice`, `machine.slice` or `qemu.slice` (`.` is the top), and Enter; the view reads two levels below it, at most 512 groups, and refreshes live. Group names are shown relative to the root you chose (the root itself is `.`) and, when too long, cut in the middle so both ends stay visible; Enter shows the full path. Columns are CPU cores (the broker SDK's rate from two reads of the same group, `sampling ?` until then; a group the watch does not resend because nothing changed shows `0.00` once later whole collections have passed, and a stalled stream keeps its last value and shows its age in the title), throttled/total CPU periods, memory against its limit, OOM kills and tasks. At 512 groups the view says so and asks for a narrower root. `CPU quota unlimited` with throttled periods means the group has no limit of its own; a parent group can throttle it. Enter shows each section: CPU time and quota, memory peak, `high`, `low`, `min`, `max` and swap limits, hierarchical OOM events, task limit and fork failures, per-device block I/O, and CPU, memory and I/O pressure. Every value keeps its state: `unlimited` is a limit of `max`, while `controller disabled`, `pressure disabled`, `missing`, `denied`, `malformed` and `failed` name why a value is absent. None of them is drawn as `0`. I/O rows are block I/O submitted by the group's tasks per device; stacked devices each count the same I/O, so rows must not be summed, and ZFS, network storage and kernel-thread I/O are not counted. A group removed and recreated under the same path is a new group with no inherited rate. Linux with cgroup v2 at `/sys/fs/cgroup` only; other targets show the broker's error.
- **Disks** adds a host-wide **I/O pressure** header (Linux PSI; absent elsewhere) and a **Queue** column: the average number of requests in the queue or in service over the last interval (`?` until a second collection). The selected disk shows cumulative read and write request time, in-flight I/O, and, on Linux, the device number, merged reads and writes, weighted queue time, discards and flushes with their rates and mean time per request. Flushes are absent for partitions and device-mapper, md, zvol and NVMe multipath devices, which the kernel does not count. Under `d` the timing source is shown because its meaning differs between Linux diskstats and Darwin IOKit. Absent timing is `unavailable (absent)`, not `0 ms`.
- **Disk details** (location internal or external, SSD or HDD, virtual disk, and verified local mount points with their capacity) come from a separate unary read that needs the **device-details** grant below. Without it, the selected disk says `not granted` instead of guessing. Volume capacities are per filesystem and must not be added together.
- **Drives** (Linux) lists each enclosure (drive shelf or backplane) with its slots, then the physical drives: model, transport, identity strength (WWN, serial, path only, kernel name) and every block device that presents the drive. It needs the **drive-topology** grant. The tab reads once when it opens and `r` reads again; nothing polls. A two-line header states the collection policy and what was read. **Collection is passive by default:** the broker reads sysfs only and sends no command to any device, so slots carry kernel and HBA numbers but no enclosure status. A slot without status says why: enclosure queries not granted, or an enclosure family the broker refuses because it is reported to reset on SES queries. Read-only SES status, indicators and labels need the separate **enclosure-queries** grant; the console never turns it on itself. A slot names a drive only under the broker's join rule, and its detail names the evidence: the enclosure's own SAS address, kernel and HBA agreeing, or the HBA's number only. `no OS device` means the enclosure reports an installed drive this host does not present; another host sharing the shelf may. Serial numbers and WWNs are sensitive.
- **ZFS** (Linux, OpenZFS) shows the ARC cache (size, target, minimum and maximum, data and metadata, the evictable and reclaimable part, hit ratio over the last interval, second-level cache, throttles) and one row per imported pool with its kernel state. The header reminds that `MemAvailable` does not count the ARC. Pool configuration and devices are not read here. A host without the zfs module shows `Not available on this host`.
- **Sensors** (Linux hwmon) lists temperature, fan, voltage, power and current channels with value, limits, raised alarms and the access class (`cpu`, `bus`, `firmware`, `device`). Only status `ok` carries a value; `not read` (drivetemp would spin up a sleeping disk), `timed out`, `busy`, `denied`, `unavailable`, `malformed` and `no value` say why there is none. Chips other than CPU sensors are read at most once per 30 s for the whole broker; the detail shows how old the read is. An alarm or limit the driver does not provide shows `—`, not `none`.

A tab whose probe the connected broker does not know shows `Not supported by this broker` instead of an error or an empty table; update the bundled broker. A facility the host lacks, such as ZFS or hwmon, shows `Not available on this host`.

### 2 · Processes

The process view builds the whole committed caller-scoped forest, not just the current screen. Verified parent lifetime references form edges; missing or ambiguous parents remain roots. Cycles and incomplete identity are disclosed instead of inventing ancestry. A process's PID alone does not identify its lifetime.

At 80 × 24, the default is one dense forest table; Enter opens a full-width resource inspector. Wider panes put the selected inspector beside the table and scale it with the available space. Aligned facts show PID, state, threads, and verified/unverified lifetime identity above the real CPU/RSS cards. Columns prioritize PID and process name, then state, CPU%, and RSS; smaller widths drop lower-priority columns. Total is known only for complete committed caller-scoped enumeration; loaded and shown counts remain separate. Moving selection never requests sensitive enrichment.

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
| `o` | Show only one Linux control group and the groups below it, such as `lxc/201` or `qemu.slice/300.scope`; an empty entry clears the filter. |
| `r` | Resynchronize from a new baseline. |
| Esc | Leave diagnostics first; otherwise clear an active filter or close detail. |
| `t` | Request a TERM confirmation, if separately authorized. |
| `K` | Request a KILL confirmation, if separately authorized. |
| `f` / `n` / `h` | Open files / connections / threads of the selected lifetime; needs `process_inventory`. |

Enter in search mode keeps the filter and stops typing; Esc clears it. The table formats visible rows, while collapse and selection track stable process identities.

CPU% is **100 × logical cores used**: one fully used logical core is 100%, and multithreaded work may exceed 100%. Broker derives requested portable rates from consecutive native cumulative counters and monotonic native-read timestamps. The first sample, reset, missing counter, or discontinuity remains unknown (`—`), and the summary line counts such processes as `N without CPU`. The broker keeps two samples of each lifetime and measures against one 250 ms to 30 s older, so a fresh watch right after another one already has values. macOS restricts task metrics for protected or other-user processes; the console does not elevate privileges or turn denials into zero.

The control group filter (`o`) is applied by the broker on Linux; the summary line names it. The console also checks every returned process: a broker built before the filter ignores it and returns all processes, and the pane then says `Not supported by this broker` instead of showing them as members. On macOS and Windows the broker refuses the filter.

RSS is native resident bytes, not macOS Activity Monitor's physical footprint and not a percentage of host memory. The inspector retains at most **60 numeric samples for the selected verified lifetime**, not process snapshots or a full-fleet history. Graphs show real observations only, with gaps for missing metrics. CPU axes expand above 100%; RSS scales against the selected observed peak. Sorting preserves selection identity; Home jumps to the highest-ranked row.

Selected detail explicitly asks for executable, arguments, cgroup, and cumulative read/write bytes. It does not collect environment variables.

Two further reads are independent launch grants, off by default and unrelated to `process_control`. Each applies only to the selected, lifetime-qualified process after Enter or a key press; moving the selection requests nothing.

- **`process_detail`** (`--process-detail` with `--local`): Enter also reads the broker's verified-lifetime detail and shows it under `d`. It lists executable, user and system CPU time, virtual and resident memory, page faults, disk I/O, Linux proportional (PSS) and private resident memory, Darwin footprint and wakeups, the Linux **namespaces** (nested PID chain, the inode of each namespace type, UID/GID maps; a type the process may not read says `denied by the OS`, an unset map says `unset (identity)`), and the Linux cgroup **limits** (memory current, max and limit events; CPU quota and throttled periods; task count and maximum). Cgroup values describe the group, not this process. Every value carries its own status: `denied by the OS`, `unsupported on this platform`, `unavailable (native error)` or `absent (not reported)` are all distinct from a measured `0`, and `unlimited` is distinct from an absent limit.
- **`process_inventory`** (`--process-inventory` with `--local`): `f` lists open files (including Unix sockets, and on Linux device numbers, the filesystem's device, the anonymous-inode class such as `eventfd` or `kvm-vm`, and the interface attached to a TUN/TAP descriptor; a number the kernel did not report is omitted, never shown as `0:0`), `n` lists the process's TCP and UDP connections, and `h` lists its threads. The result opens in diagnostics and is bounded to 150 shown rows. The status line states the row count, whether the broker truncated or skipped rows, and whether visibility was partial. An empty or partial list is not proof that nothing is open. Without the grant, the keys explain which grant is missing and send no request.

Open-file paths and socket addresses can be sensitive; the console escapes and bounds them, retains them only for the selected process, and clears them when the selection changes. The preview is bounded, and inaccessible fields remain unavailable. Arguments can contain secrets despite terminal escaping; inspect disposable or appropriate targets, and do not assume screenshots or recordings are safe to share. Working directory, descriptor lists, and memory maps are not supplied by this process schema.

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
| `u` | Switch between the service list and **units**: every loaded systemd service **and timer** with a Kind column. Linux systemd only; elsewhere the broker's error is shown. |
| `p` | Show current process membership of the selected service (needs `service_processes`). Details focus shows the result. |
| `s` / `x` | Request start / stop for supported, separately granted systemd units only. |
| `r` / `l` | Request restart / unit reload for supported, separately granted systemd units only. **Lowercase `r` is not refresh.** |
| Esc | Return to the list and invalidate inspection, or cancel confirmation. |

After a verified inspection, the inspector also shows the native result, main-process exit status and wait code, when the unit became active and last changed, and its invocation ID, each as `—` when the manager did not report it. On a systemd host Enter also reads the selected unit's properties (type, triggers, next elapse for timers, `Requires`/`Wants`, limitations); Tab shows them. A main PID is an observed association, not a process lifetime. Timers can be inspected but not controlled. The units list is event-driven, so a quiet host sends nothing; the console therefore asks the broker a cheap question every 10 seconds. `LIVE · quiet` means the broker answers but nothing changed; `NO RESPONSE` means it has not answered for 30 seconds. After an accepted restart, the operation evidence reports a separate **Recovery** observation (running, failed again, timed out, unavailable, or not requested); it is not the job outcome and does not promise future health. Launchd rows show the historical native wait status as `Exit status`, not as an exit code.

**Service processes** (`p`) need the independent `service_processes` grant (`--service-processes` with `--local`). The read names exactly one service (in the units list it also pins the observed manager generation) and lists member names, cumulative CPU and resident memory. For systemd it also shows the cgroup's own CPU and memory charge, which is not the sum of the members. Launchd membership covers the main process only. The result states `PARTIAL` and its limits when evidence was incomplete. Members are not process-control targets: this grant never authorizes a signal. The result shows how long ago it was read, and it is cleared when the selected service changes state or restarts. Without the grant, a one-line `Not granted: service_processes` notice appears in the toolbar.

Arrows keep selecting units after Enter. Only explicitly focused detail uses navigation keys for scrolling; its exit cue stays visible while loading. Numeric view switching and global help remain available in passive inspection and diagnostics. Search and action confirmation still capture input. Ordinary detail uses aligned native facts and explicit sampled/verified state. Launchd shows sampled state, PID, label, and reported scope, without inventing systemd dependencies or control grants. Supported control inspection adds verified state, load/PID, manager/scope, dependency counts, description, and granted actions. `d` reveals supporting diagnostics without granting authority. A displayed main PID never authorizes process control.

For supported systemd units, the action workflow is deliberate:

1. Press Enter to inspect the exact unit.
2. Request one of its explicitly granted actions.
3. The console reinspects the unit and manager generation before opening confirmation.
4. Read the complete target. Scroll with Down/Page Down when the confirmation is taller than the pane.
5. Press `y` to submit once. `n` or Esc cancels. Enter alone does not approve a service action.

Control currently supports **Linux systemd, system scope, already-loaded canonical units only**. An alias does not broaden an exact-name grant. Reload means the unit's reload operation, not manager reload or daemon re-execution. The broker uses fixed native job mode `fail`; it does not run `systemctl`, `sudo`, or a command string, load arbitrary unit files, or request interactive native authorization.

Broker policy and native systemd permission are both required. The result distinguishes submission, native job identity, outcome, and observed state. A queued job is not completion. Timeout, cancellation, or disconnect can leave the outcome unknown after effects occurred. There is no automatic retry or rollback. Inspect the unit again before making another deliberate request. See [native service control](https://github.com/omniviewdev/systems-broker/blob/main/docs/service-control.md).

### 5 · Packages

Packages starts on **Installed**. Tab/Shift+Tab or `]`/`[` cycles **Installed**, **Available**, **Updates**, **Jobs**, and **Providers** when search or approval input does not own the keys. `m` jumps to Available; `v` opens Providers and returns to Installed when already there. Each tab owns its requests. Switching tabs stops obsolete display work, not a submitted native write.

| Tab | Source and authority |
| --- | --- |
| **Installed** | Command-free installed evidence; no catalogue refresh or native query. |
| **Available** | Official Homebrew formula/cask HTTPS metadata; explicit catalogue grant and refresh. |
| **Updates** | Structured native outdated evidence from an explicitly enrolled Homebrew owner; separate query grant. |
| **Jobs** | Retained receipts from the configured authenticated owner; socket access does not grant execution. |
| **Providers** | Inventory support, native read status, field support, format, and engine evidence—not management permission. |

Wide management tables show a compact selected fact card; at 80 × 24, Enter opens full-width facts. Name, native version, status and useful metadata come first, with word-wrapped, hanging-indent values. `d` opens technical policy, snapshot and identity evidence. Esc returns from technical evidence to facts, then closes facts, then clears a filter. Arrows, Page Up/Page Down, Home/End and their listed aliases scroll detail. Read-only detail keeps global navigation and help available. Enter never directly applies an update.

Console owns focus, bounded page state, and approval input. The shared Go SDK owns typed discovery, cached search/paging, native selections, proposals, apply attempts, and receipt lookup. The transient Broker owns installed/catalogue adapters and launch-policy enforcement; its management grants intersect owner enrollment. The separately started owner admits work; its typed worker owns native wait, drainage, verification, and settlement. No layer auto-starts the owner.

#### Installed and Providers

Installed reads metadata offline: Linux dpkg status, APK root-layer installed text, or macOS Homebrew formula and cask records. This tab does not run `apt`, `dpkg`, `apk`, `brew`, Ruby, or another package-manager executable, query repositories, refresh indexes, elevate privileges, or perform transactions.

A count/status strip sits above the Package/Version/Arch/State table. Wide pane bodies (at least 110 columns) show a selected sidebar automatically; at 80 × 24, Enter opens a full-width detail drawer. Aligned detail shows name, version, any reported architecture, native state and kind, then explicitly requested metadata when available. Broker-reported native kind supplies formula/cask classification; the console never parses installation IDs for it. Dpkg adds relevant non-default desired/error state; no dpkg state is invented for Homebrew. READING/PARTIAL/STALE states stay visible.

- `/` searches loaded name, version, architecture, installation state, provider, scope, native ID, selection/error state, and state class.
- Enter explicitly inspects the selected installation with one SDK GET for bounded metadata and description, then opens or focuses its detail. Moving rows does not request enrichment. Esc, Enter, or `q` closes detail; Esc in the list clears the filter.
- `r` explicitly rereads the native database, including from detail mode.
- `d` toggles a separate full-width Diagnostics drawer at either size, exposing provider, native identity/revision, coverage, age, errors, and limitations without a new read. Esc, Enter, or `q` closes it.
- Detail uses Up/Down or `j`/`k`, Page Up/Page Down or `Ctrl+U`/`Ctrl+D`, and Home/End.
- Enter accepts search typing; Esc restores the previous query; `Ctrl+U` clears typing.
- `v` opens Providers without changing the installed filter or selected installation. Enter shows compact field/support columns, installed format, native read status, and engine evidence. `d` adds provenance, selectors, bounds, and coverage notes. `r` refreshes Providers only. `v` or Esc restores Installed. Read-only fields and diagnostics leave global view navigation and help available; arrows/page keys scroll locally. Moving inventory rows never requests enrichment, provider discovery, a catalogue refresh, or a native update query.

On Linux, provider is `dpkg`, scope is `system`, and the default database is `/var/lib/dpkg/status`. Versions such as `2:1.4.0-3ubuntu2` and multiarch rows remain separate. Residual `config-files`, broken states, held selections, and error flags are not all “installed.” The status file excludes pending update fragments, other databases, containers, unmanaged software, and payload contents.

When the default dpkg database is absent, Linux selects APK `/lib/apk/db/installed`, scope `system:layer:0`. Denial, malformed dpkg evidence or an unexpected object type never selects another provider. This APK adapter reads unversioned installed text for the root layer only; it does not invent a current engine version, world/solver reason, repository state or alternate-layer coverage. Selected metadata may include native license, origin, build time, source commit, installed size in bytes, and explicit broken-files/scripts/xattrs flags. Missing values remain unknown, and recorded false/zero remain distinct.

On macOS, provider is `homebrew`, scope is `prefix:<absolute-prefix>`, and native IDs are `formula/<name>/<version>` or stable `cask/<token>` with a separate version field. Every installed keg revision remains distinct; formula and cask records never merge by display name. Discovery checks standard prefixes, an absolute `HOMEBREW_PREFIX`, and safe PATH entries without executing a program. It reads installed receipts and cask metadata directly, with bounded files, records, and traversal. A legacy Ruby cask definition is only a presence marker; it is never executed. Architecture appears only when supplied by a receipt, never guessed from the host. Installed metadata does not prove that payload files exist or work, and this is not Apple installer-receipt or whole-host inventory.

The console follows bounded list continuations and retains at most **65,536 entries, 256 pages, and 8 MiB** of encoded inventory. Inventory never starts a package watch or requests enrichment. Selected inspection may show recorded homepage, source, maintainer/section, approximate dpkg size, Homebrew request/dependency flags, installation time, tap and recorded manager version when present. Missing evidence, explicit false and zero remain distinct; an absent cask receipt does not become fabricated metadata. Description and metadata use only bounded native installed evidence, not package-manager execution. Selection, filter removal, refresh, close and host changes cancel/invalidate old inspection so late replies cannot replace current detail. Diagnostics retain source/coverage/limitations separately. A provider or revision change while paging becomes an explicit partial read, not a silently coherent replacement.

A missing readable installed database or Homebrew installation can report unsupported or incomplete coverage; inspect Providers and diagnostics. Provider support, read status and field support are separate facts. Per-prefix Homebrew provider scopes are opaque; exact `provider_instance_id` joins do not replace existing installation IDs or legacy scopes. There is no RPM or Windows package fallback. Profiles have no package-database-path option; explicit offline files and inventory provider selection remain Broker embedding options, not Console flags. Installed evidence is not an SBOM, integrity check, update candidate, or whole-host software census. Dependency solving and vulnerability analysis are not supplied by this inventory. See [package inventory](https://github.com/omniviewdev/systems-broker/blob/main/docs/packages.md).

#### Available: refresh explicitly, search the cache

Available browses official Homebrew formula and cask catalogues, independently of installed inventory and native execution. Only `r` requests HTTPS data. Enter, row movement, search, paging, and switching sources do not refresh. The cache belongs to the transient Broker, not a persistent Console catalogue store; reconnecting does not promise a warm cache.

| Key | Action |
| --- | --- |
| `f` / `c` | Select formula / cask source and read its cache. The sources have independent snapshots. |
| `r` | Explicitly refresh the selected official source, if `allow_catalogue` permits it. |
| `/` | Edit a literal cached-snapshot query. Enter applies; Esc discards typing; `Ctrl+U` clears it. |
| `n` / `b` | Read the next cached page / return to the first cached page. `b` is not a previous-page command. |
| Enter / `d` | Open selected facts / technical snapshot and policy evidence. No install action exists. |

Search permits at most **256 UTF-8 bytes and eight terms**. Cached pages are snapshot-bound; replacing a generation invalidates old continuations rather than mixing results. Failed refreshes preserve any prior snapshot as stale evidence. Complete count, generation, retrieval/last-attempt time, error, and limits remain distinct from the selected row's metadata.

Refresh uses only the official `https://formulae.brew.sh/api/formula.json` or `https://formulae.brew.sh/api/cask.json` source. Installed names, versions, and search terms are not uploaded. HTTPS authenticates the transport origin; the source digest is **not a signature**. A public version, name match, bottle flag, or catalogue entry proves neither installation, installability, provenance, nor upgrade authority.

#### Updates: exact native selection, then full review

Updates initially lists exact managed provider scopes and their query/formula policies. Enter selects a provider without running Homebrew. Press `r` separately to request one full-prefix structured native outdated query. Queries execute trusted provider code and can have disclosed cache/network effects; they are not command-free inventory reads. `p` returns to provider selection; Esc also returns from the target list. Native query grants and an already-running authenticated owner are required.

After a complete snapshot exists, `/`, `n`, and `b` search/page that snapshot only. No process runs per row, keystroke, or version comparison. The console shows raw native installed/current versions, pin/HEAD evidence, eligibility, and unsupported reasons. It never substitutes SemVer, lexical ordering, or catalogue matching for native update authority. Incomplete native output does not establish a complete count or eligible selection.

**Casks are information-only.** Catalogue browsing and native outdated facts do not permit cask execution. Installer/privilege/greedy policy is unsupported, including `latest` and `auto_updates` cases. Pins, HEAD, aliases/renames, and unknown selection proof do not authorize formula apply.

Native execution requires the reviewed Homebrew core **`1cd7b3e1341b257955f5d31106637d7696019129`**, plus the owner's full code, effective configuration, definition, trust, and policy checks. A matching digest is not compatibility approval for another interface. Unknown or modified profiles remain inspection-only. Do not downgrade production Homebrew to match this core or point new execution grants at an unreviewed production installation. Public catalogue browsing and installed inventory need no native execution enrollment.

Native acceptance used an owned isolated macOS Homebrew fixture with explicitly selected `darwin-admin-git-v1` trust policy. The production default remains `strict-v1`. That fixture result does not approve ambient production Git/Homebrew state or establish native Linux execution.

For an eligible exact formula from the current complete native snapshot:

1. Select the formula and press `u` to request a proposal. Enter only opens read-only evidence.
2. Read the exact target, observed installed/candidate versions, provider/owner identity, expiry, and complete **native current-policy effect envelope**.
3. Scroll through every line without skipping unread sections. Review all eight boundaries: code, network, cache, dependencies, scripts, cleanup, elevation, and external races.
4. Press `a` after full review to open typed approval. Type the **exact phrase shown**, including case and spaces.
5. Press Enter to submit that reviewed proposal once. Enter without the exact phrase never applies. Esc leaves typed approval; Esc from review closes the proposal.

Approval covers disclosed native effects, **not a frozen solver/dependency/version changeset**, an atomic transaction, or a sandbox. Source builds, dependency/dependent repair, scripts, downloads, and external races can matter beyond the requested target. Fixed argv, non-root identity, no controlling terminal, provider environment controls, and supervision do not universally contain trusted native code. There is no arbitrary command, force/overwrite, provider self-update, cleanup, automatic retry, or rollback control.

Expired, mismatched, incomplete, or changed proposals cannot submit. Close review and deliberately request fresh evidence/proposal rather than replaying approval. The authoritative [Broker package-management contract](https://github.com/omniviewdev/systems-broker/blob/main/docs/package-management.md) defines enrollment, effect boundaries, worker ownership, and protocol limits.

#### Jobs: receipts, not progress theatre

Jobs reads durable receipts from the configured authenticated owner. Compact cards keep submission certainty, native outcome, verification, active barrier, continuing-effect uncertainty and output loss visible. Enter expands facts; `d` opens technical context. `r` rereads retained jobs, `n` loads the next page, and `b` returns to the first. Only the selected active job polls, once per second while Jobs owns it. Leaving Jobs stops Console polling, not native work. No percentage or success animation substitutes for evidence.

Read these facts separately:

| Evidence | Meaning |
| --- | --- |
| **Phase** | `ADMITTED`, `PREPARING`, `APPLYING`, `VERIFYING`, `COMPLETED`, or `INDETERMINATE`; not an upgrade-success percentage. |
| **Submission** | `NOT_SUBMITTED`, `SUBMITTED`, or `MAY_HAVE_SUBMITTED`; native effects may exist without an acknowledgement. |
| **Native result** | Observed start/exit, outcome, and optional exit code/signal; successful exit is not target verification. |
| **Verification** | Independent requested-target complete before/after installed-version lists, expected version, observation time, status, and reason; not application health. Older retained versions do not disappear from the evidence. |
| **Output and ownership** | Byte/truncation/drain evidence, cancellation support, active barrier, ambiguity/recovery reasons, and continuing-effect uncertainty. Raw provider output is not rendered as terminal text. |

Compact cards show one installed version plus a remaining-version count; `d` exposes the complete lists. For the accepted fixture, before means **1.0.0 and 2.0.0**, and after means **1.0.0, 2.0.0, and 3.0.0**—not an exclusive 2.0.0-to-3.0.0 replacement. No cleanup was requested. Native exit **0**, complete drainage, requested-target verification, output truncation, and continuing-effect uncertainty remain independent facts.

The typed worker owns native wait, output drainage, verification, and settlement independently of the Console, transient Broker, and owner listener. Closing the app, losing SSH, or stopping/restarting the listener does not cancel or recreate an applying update. Cancellation after native submission is unsupported or too late. Neither pipe EOF nor requested-target verification proves every script effect has ceased.

**If acknowledgement is lost, treat the operation as possibly submitted. Do not submit again.** Open Jobs and press `l` for read-only lookup using the original attempt token and intent digest still held by this Console session, against the same authenticated owner/store. After reconnecting, use `r` to list that owner's retained receipts. `NOT_FOUND`, an expired lookup, missing owner, or missing receipt never proves safe replay. Do not switch owners or delete owner state to bypass uncertainty.

Storage-quarantined receipts explicitly show unknown target/native/verification/code evidence and possible submission. A name, installation, or catalogue match cannot reconstruct that lost evidence or grant an action. Keep recovery read-only; no retry, replay, cancellation, or inferred settlement is offered.

### 6 · Network

Tab/Shift+Tab cycles **Interfaces**, **Routes**, **Neighbors**, and **Sockets**. `/`, `r`/`Ctrl+R`, Enter, `d`, Esc, and `[`/`]` behave as in Overview. Enter shows aligned selected native facts; `d` adds technical source/coverage context without a new probe. Framed tables keep optional detail below at 80 × 24 or beside the list at 120 × 40.

Interface details separate link health from traffic. Link state, link speed (reported capacity, not throughput), RX/TX errors and RX/TX drops come from the interface record; each shows `unavailable (absent)` when not reported. On Linux the **Link** column names the relation of each interface: a bond and its mode, a bridge, a VLAN and its parent, a member of a bond or bridge (`in vmbr0`), or the link type (`veth`, `tun`). The State column shows `no link` when an administratively up interface has no carrier. The detail adds the carrier and how often it changed (a rising count is a flapping link), duplex, the link error classes (CRC, frame, length, missed, carrier, collisions and others) with the classes that rose in the last interval, and bond, bond member, bridge, bridge port and VLAN facts. When the broker marks the counters themselves unavailable, the table and details say `unavailable` instead of showing zero totals. Interface kind (Wi-Fi, Ethernet, loopback, bridge, tunnel) comes from the separate **device-details** read below; without that grant the selected interface says `not granted`.

Native sources include Linux netlink/SOCK_DIAG, Darwin routing/sysctl and accessible libproc socket data, and Windows IP Helper/socket tables. Actual capability and coverage govern what appears. Administrative interface state is not proof of connectivity. Cumulative counters are not rates; socket ownership and namespace visibility can be incomplete. Polling may miss short-lived sockets. This pane does not capture packets, change routes, run reachability probes, or claim that an empty socket table proves no connections exist.

### 7 · Identity

Tab/Shift+Tab cycles **Users**, **Groups**, and **Context**. Enter opens aligned account/credential facts; `d` adds source, membership detail, coverage, and collection context. The shared observation keys and optional detail splits apply.

These are bounded local-account and effective-credential observations, not a directory-wide identity audit. Native providers use local Linux account sources, Darwin account/credential interfaces, and Windows SID/token and account APIs. Effective context describes the broker's current identity and accessible groups; it is not an elevation promise. No password hashes or authentication secrets belong in these rows.

### 8 · Capabilities

Tab/Shift+Tab cycles **Probes**, **Fields**, **Runtime**, **Policies**, and **Policy records**. Select a probe before moving to Fields to inspect its typed payload schema. Enter opens compact status, reason, and selected facts. `d` adds source, supported operations, privilege/dependency reasons, limitations, and collection context. The shared observation keys apply.

**Policies** manages the broker's [collection policies](https://github.com/omniviewdev/systems-broker/blob/main/docs/collection-policies.md): YAML files that describe records read from local Ceph admin sockets or files. A loaded policy lives only in this session: it ends when you disconnect, and the console never loads one by itself.

- `v` asks for the path of a local policy file and validates it, first as the broker compiles it and then with the connected broker; `l` validates and loads it. Problems are listed at the top with the file, line and column (`policy.yaml:16:7`), their code and message; Enter shows the whole line. Nothing loads while a problem remains. Warnings, such as a command rate above half of a Ceph socket's budget of 30 commands per minute, are listed too and do not stop a load.
- The two-line header states the session lifetime and what the launch grant permits. Each grant source is a row: kind, path globs, owners, data classes, and whether sensitive data (`read_sensitive`) is granted.
- Each loaded record type is a row with its policy, version, capability state, warnings, and the limitations of the last collection you watched (for example `command_budget` or `sensitive_omitted`). `u` unloads the selected policy after a `y` confirmation; its record views end at once.
- Tab from a record type row opens **Policy records**, which watches that record type live. Its columns come from the record type: labels, column order and hidden fields from the policy's `display` hints, units (bytes, durations, times, percent) from its fields. A value the source did not report reads `not reported`, never `0`; a sensitive field without the grant reads `omitted (sensitive)`. The header names the record type and the codes of the last collection's limitations; Enter then `d` lists them in full.

Loading needs the `collection_grants` launch grant (below). Without it, Policies says `Not granted` and only validates. A broker that predates policies is shown as `Not supported by this broker`.

Compiled support is not runtime availability. A probe can be unavailable because of policy, OS support, missing native facilities, namespace restrictions, or native permission. Field presence also matters: an optional absent value differs from zero, while some ordinary scalars cannot express that distinction. Runtime metadata describes the negotiated source and coverage; it is not a synthetic all-green compatibility report.

### 9 · Diagnostics

Tab/Shift+Tab cycles **Health**, **History**, **Trace**, and **Logs**. The shared observation keys apply, except in Logs, which has its own keys.

- **Health** reports broker runtime/collection facts such as goroutines, heap, allocations, GC, and available native RSS. It is not a health check for every application on the host.
- **History** reads broker-retained **diagnostic batches**, not process/file/service action history or a system audit log. Open Health first to obtain a committed, source-qualified token. The console requests retained history without starting collection, from the beginning of that source, and loads at most 128 batches or 1 MiB. An evicted baseline or real resynchronization requirement is shown rather than skipped. History is bounded, in memory, and lost with the broker session.
- **Logs** shows the broker's native log sources (journal, kernel, one systemd unit, or macOS unified log) and needs the independent **logs** grant: `logs: true` in a profile, or `--logs` with `--local`. Log messages can contain secrets and are read under the broker's own OS identity, so the grant is off by default and applies to the whole session. Without it, the view explains how to enable it and reads nothing. Enter follows the selected source live; `H` reads up to 15 minutes of bounded history for the journal or one systemd unit; its limits come from the broker's log capability record, and the view says `history limits unknown` if that record cannot be read; `r` rediscovers sources; Up/Down/Page Up/Page Down scroll and End returns to the newest; Esc stops following. Discovery can be `PARTIAL`, a source can be unavailable with a stated reason and remediation, and an empty window is not proof that no events occurred. Following keeps at most 500 entries and does not resume after a lease ends or the connection drops: the view says the retained entries are stale. Messages are escaped, clipped to 1 KiB, and never written to disk. Entries the broker shortened or could not render as text say so. History is a finite sample, not a replay checkpoint, and does not continue into a later follow.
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

The observation grants below are independent of each other and of `process_control`. Each defaults to `false` and does not widen another.

| Profile field | `--local` flag | Authorizes |
| --- | --- | --- |
| `process_detail` | `--process-detail` | Verified-lifetime detail for the selected process (Processes, Enter). |
| `process_inventory` | `--process-inventory` | Open files, connections and threads for the selected process (Processes, `f` `n` `h`). |
| `service_processes` | `--service-processes` | Process membership of one selected service (Services, `p`). |
| `logs` | `--logs` | Native log discovery, history and live messages (Diagnostics, Logs); messages may contain secrets. |
| `resource_groups` | `--resource-groups` | Reading Linux cgroup v2 resource groups below a chosen root (Overview > Groups). The broker has no launch permission for this; the grant gates the console read, and the console sends nothing without it. |
| `device_details` | `--device-details` | Disk location and medium, verified local mount points, and interface kind (Overview > Disks, Network > Interfaces). |
| `drive_topology` | `--drive-topology` | Physical drives with serial numbers and WWNs, enclosures and slots from sysfs (Overview > Drives). Sends no command to any device. |
| `collection_grants` | `--collection-grants FILE` | Collection policies of the session may read the sources the named grants file lists (Capabilities > Policies). The file uses the broker's format: `sources:` entries with `kind` (`ceph_admin_socket` or `file`), `path_globs`, `owners`, `data_classes` (`read`, `read_sensitive`, `read_expensive`) and an optional `min_interval`. A profile names the file by its absolute path. The console reads and validates it when the session starts, with line numbers on errors, and never writes or widens it. Grant `read_sensitive` only when object names and configuration values may be read. |
| `enclosure_queries` | `--enclosure-queries` | Read-only SES diagnostic commands to enclosure processors for slot status, indicators and labels. **Requires `drive_topology`**; a profile or command line with only this grant is refused. Some enclosure modules are reported to stall on these commands and reset, dropping their disks; the broker refuses the known families even with this grant. Grant it only for enclosures known to tolerate SES queries. |

The broker also has an application-icon grant. The console draws no process icons, so it never requests it. These fields and flags are read when a session starts; they cannot widen an already-launched broker. Flags require explicit `--local`:

```sh
./systems-console --local --process-detail --process-inventory
./systems-console --local --service-processes --logs
```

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

Repeat `--root ID=PATH` for additional roots, up to eight total. Any explicit root replaces the Home/Working directory defaults. Without explicit roots, `--local` already enables bounded previews for its default roots. With explicit roots, `--read-content` enables previews in **all** those roots; otherwise they are metadata-only. `--no-filesystem` conflicts with `--root`, `--read-content`, and `--observe-metadata`. Filesystem/process flags require explicit `--local`; they cannot grant a selected SSH or saved target authority. `--local` and `--connect` are mutually exclusive. Use a saved profile for service grants or remote grants. Package roles follow their own independent policy below.

### Package authority: opt in one role at a time

All package-management roles default to off, including for `--local`. Inventory, filesystem/content grants, SSH login, process control, service grants, and a confirmation prompt grant no package execution authority. Normal Broker startup remains transient and listener-free. Neither Console nor SSH deployment installs, starts, or restarts a package owner.

| Explicit local flag | Saved `package_management` field | Authority |
| --- | --- | --- |
| `--package-catalogue` | `"allow_catalogue": true` | Permit explicit official public catalogue refresh. No owner, native query, or upgrade is required or granted. |
| `--package-owner /absolute/socket` | `"owner_socket": "/absolute/socket"` | Connect to an already-running owner for discovery and retained receipts. A socket alone grants no native execution. |
| `--package-queries` | `"allow_queries": true` | Permit native full-prefix queries; requires an explicit owner socket and the owner's matching grant. |
| `--package-upgrades` | `"allow_upgrades": true` | Permit eligible exact formula proposals/submission after review; requires queries, an explicit owner socket, and the owner's formula-upgrade grant. No automatic apply. |

These four CLI flags require **explicit `--local`**. They do not modify saved profiles, grant a `--connect` target authority, or create an owner. Catalogue permission is independent of query/upgrade permission. The transient Broker's grants intersect the owner's enrolled prefix and policy; neither can widen the other.

For a saved browse-only target, use this complete schema-version-1 document. It adds no filesystem roots and no native execution:

```json
{
  "version": 1,
  "servers": [
    {
      "id": "local-catalogue",
      "name": "Local public catalogue",
      "local": true,
      "filesystem_roots": [],
      "service_grants": [],
      "process_control": false,
      "package_management": {
        "owner_socket": "",
        "allow_catalogue": true,
        "allow_queries": false,
        "allow_upgrades": false
      }
    }
  ]
}
```

Connect with `./systems-console --config /absolute/private/config.json --connect local-catalogue`. Omitting `package_management` preserves zero authority in existing profiles. When present, it must be a JSON object with only the four exact lowercase keys above: `owner_socket` is a string; the three grants are booleans. `null`, string/number booleans, duplicate/unknown/case-variant fields, nested objects, executable paths, arbitrary argv, and an inner `version` field are rejected. Do not paste Broker launch-policy encoding into this object.

`owner_socket` must be an absolute POSIX Unix socket path, at most **103 UTF-8 bytes**, with no control characters. It is interpreted on the **Broker host**, including over SSH—not on the client, and not as a forwarded socket. Query permission without a socket is rejected. Upgrade permission without both a socket and query permission is rejected. Native access/private-path checks still apply when connecting. The add-target form does not configure package authority; use the private profile document.

The following examples connect only to an owner the operator has **already started for an owned, reviewed disposable Homebrew prefix**. They do not start it or bypass native enrollment. Do not use an unreviewed production installation or downgrade production Homebrew to satisfy a fingerprint. The paths are operator examples, not automatically created directories.

```sh
# Owner discovery and retained receipts only; no native queries.
./systems-console --local --no-filesystem \
  --package-owner /private/operator-run/package-owner.sock

# Separately permit trusted native update queries, not upgrades.
./systems-console --local --no-filesystem \
  --package-owner /private/operator-run/package-owner.sock --package-queries

# Separately grant formula-upgrade authority for the reviewed disposable setup.
# The UI still requires a fresh proposal, full effect review, and exact typed phrase.
./systems-console --local --no-filesystem \
  --package-owner /private/operator-run/package-owner.sock \
  --package-queries --package-upgrades
```

Owner setup, private state/socket requirements, non-root execution, the exact reviewed Homebrew control profile, and durable recovery belong in [Broker package management](https://github.com/omniviewdev/systems-broker/blob/main/docs/package-management.md). A digest records content identity; it does not authenticate a publisher, establish compatibility, or prove native acceptance. Retained receipts must remain readable even if current enrollment no longer permits execution.


## SSH authentication and trust

### Supported authentication

The in-process SSH client supports explicit private keys and certificates, usable identities from a local agent, `IdentitiesOnly` filtering, encrypted-key passphrase prompts, passwords, and keyboard-interactive challenges such as MFA. Prompts stay inside the terminal UI; passwords, passphrases, and challenge answers are not saved in profiles. Esc cancels an authentication prompt. A long error at the bottom of the screen takes up to four lines so it can be read to its end.

Local authority files, trust stores, and agent endpoints must satisfy the platform's ownership/access checks. Refusal is a safety boundary, not an invitation to make credentials broadly readable. Hardware security-key private files and external key-provider programs are unsupported; usable keys already loaded in an agent can still work. Agent forwarding is not enabled.

Omitted identity lists use supported normal defaults. Explicit `identity_files: []` means no identity files, rather than “try defaults.” `certificate_files` is separate. `agent_socket: "none"` explicitly disables the agent; an empty socket setting selects the normal default. A literal `none` identity/certificate setting means no file, not a filename. Do not rely on an empty value to cancel an explicit disable.

### Verify every host key

All configured known-host files participate in verification. `host_key_alias` consistently selects the trust name when configured. Certificate authorities, principals, revocation, and host certificates use the underlying Go SSH/known-host semantics; this is not a claim of full OpenSSH feature parity.

For an unknown key, the console shows the host, algorithm, fingerprint, and permitted enrollment path. Verify the fingerprint through an independently trusted channel **before** pressing `y`. `n` or Esc rejects. A key that changed or was revoked cannot be replaced or accepted through this prompt. If no safe enrollment path exists, configure trust explicitly instead of weakening verification. Once a trust write is committed, exiting does not promise to roll it back.

Strict checking cannot be disabled. `StrictHostKeyChecking` imports only `yes` or `ask`; `no` and `accept-new` are not silent shortcuts. Disabling both user and global known-host databases is rejected. A broker bundle hash does not authenticate an SSH host.

### A constrained config reader, not OpenSSH

Discovery reads the selected config and bounded ordered `Include` files. It lists literal aliases, preserves source/line information, and never runs commands, resolves DNS, or attempts host connections just to populate the picker. Host patterns/defaults and statically supported Match conditions can contribute to a selected literal alias; potentially matching conditions that cannot be evaluated safely produce an incompatibility error.

Supported selected semantics include hostname/user/port, identity and certificate files, identity-agent selection, identities-only, known-host files, host-key aliases, strict host-key checking, and bounded `ProxyJump`. Native `ProxyJump` supports at most **four hops**, with authentication and host verification for each hop and the target. A config field accepting more references does not raise that session limit.

Relative Includes in your own file use your `.ssh` directory; relative Includes in the system file resolve against `/etc/ssh`; they do **not** become relative to every included file. Use explicit absolute paths when that distinction matters.

### What changed with the shared SSH packages

SSH targets, configuration, authentication, routes and trust now come from the broker's shared packages (`sshtarget`, `sshconfig`, `sshauth`, `sshroute`), not from code inside the console. Your profile file keeps its format; nothing needs editing. User-visible differences:

- **System configuration.** With no `--ssh-config` (or empty `ssh_config`), aliases come from `~/.ssh/config` and then the system `ssh_config`, first value winning, as OpenSSH does. That includes distributions that ship the system file elsewhere (for example Fedora and openSUSE: `/usr/etc/ssh/ssh_config` when `/etc/ssh/ssh_config` is absent or a dangling link). An explicit `--ssh-config` path is read alone, as with `ssh -F`.
- **Canonical host names.** Host names are compared in one canonical form: lowercase, no trailing dot, IP literals in canonical form, IPv4-mapped IPv6 written as IPv4. A different key for a host recorded in a plain line is always reported as changed, whatever the spelling. A hashed record matches only the exact name it hashed, so a hashed entry made for another spelling shows the host as unknown.
- **Clearer errors.** A failed hop names itself and what it was doing (connecting, authenticating, opening the next channel). After a successful host check, an authentication failure also lists likely causes, such as an expired or not-yet-valid user certificate or an identity skipped by policy.
- **Connection loss.** The route sends keepalives; a server that stops answering ends the session instead of hanging.
- **Credentials.** Agent connections and prompt budgets live only for the dial and are released as soon as the connection is established or has failed. Prompts name the hop they belong to.
- **Imported aliases** also carry cipher, MAC, key-exchange and host-key algorithm restrictions and `HashKnownHosts` from the SSH configuration. Saved profiles do not store them.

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
| Package inventory | Offline dpkg status; root-layer APK only when the dpkg database is absent | Offline Homebrew formula kegs and casks, prefix-scoped and version-qualified | Default unsupported |
| Files | Held native roots and separately authorized regular-file ranges | Held native roots and compatible nonblocking regular-file checks | Experimental handle-relative implementation; native acceptance unavailable |
| Active tracing in this console | No profile policy; not started | Not started | Not started |

Public Homebrew catalogues are a separate HTTPS/cache surface, not another installed-inventory provider. Native update execution is Homebrew-only under its reviewed control profile and explicit owner/query/upgrade policy; dpkg/APK transactions, cask execution, and Windows package execution are unsupported.

Current acceptance boundaries:

- Earlier broker telemetry native results belong to their exact broker revisions and workloads. They do not prove the current console or newer filesystem/service/package features.
- The newer broker filesystem slice has Linux arm64 and macOS arm64 native evidence. Its Windows implementation remains **experimental and native-unverified**; other architectures do not inherit arm64 proof.
- **Windows console integration is unverified.** A cross-build, a workflow definition, or an older broker-only native run is not a Windows console pass.
- Current native Linux broker SDK proof covers 663 dpkg entries across three pages, one explicit filesystem root, a real systemd restart reported as `SUBMITTED` / `SUCCEEDED` / `done`, a native other-unit denial, an independent broker-policy denial, and remote SSH cleanup observed at 353 ms. These are backend SDK observations, not a terminal-UI visual or native frontend pass, and the cleanup timing is not a guarantee.
- Native macOS broker observations returned 1,033 launchd jobs (465 `system`, 568 `user/501`, 574 positive PIDs) and 439 versioned Homebrew records (426 formula kegs, 13 casks) on one host. These are single-host observations, not complete-host coverage, performance benchmarks, or a terminal-UI acceptance claim.
- Recorded console verification includes `make check`, native Darwin arm64 and Linux arm64 race suites with zero-issue golden lint, Windows arm64 cross-platform golden analysis, six built target archives, and a real extracted Darwin arm64 archive session that committed native host metrics, quit, and removed its staged broker. Other archive targets were built, not runtime-tested. See the [acceptance ledger](acceptance.md) for the exact scope.
- Package acceptance includes actual complete effect reviews at **120 × 40** and **80 × 24**, then a separately typed **120 × 40** Console fixture upgrade to 3.0.0. The job visibly reached `APPLYING`, native exit **0**, complete drainage, and `VERIFIED`; **1 B discarded/truncated** and **Effects unknown: true** remain explicit.
- Separate SDK evidence covers an owned fixture upgrade to 2.0.0 after initiating-client closure and owner-listener restart, with the same worker/native operation retained. Neither result settles the earlier indeterminate, still-fenced case or certifies native Linux package execution, casks, other managers, or performance. See [native package acceptance](acceptance.md#native-package-management-owned-fixture-acceptance).
- Hosted CI is configured, not claimed to have passed. These development artifacts are not a release.

For current source-pinned broker evidence and native caveats, see [platform support](https://github.com/omniviewdev/systems-broker/blob/main/docs/platform-support.md). On a real target, inspect Capabilities and each pane's source/coverage text rather than assuming the source matrix guarantees availability.

## Freshness, loss, and resource limits

Only the active pane owns its active observations. Switching views closes its streams/cursors and invalidates stale replies. Host changes use separate session generations, so a late response cannot become current data for a different session. Package Jobs polling follows this display ownership; submitted native work belongs to the separate durable owner and continues independently.

Filesystem directory tokens now belong to the shared SDK `FilesystemDirectory`, not a second frontend cursor algorithm. Navigation abandons admission immediately, then joins cleanup under the pane's existing RPC gate using the live session context. The SDK retains no pages; the console's bounded loaded window and target-only history remain presentation state. This change does not grant watches, edits or content access.

Watches begin with a committed snapshot and then apply observed full-record changes. Sampling is not a complete event feed. Gaps, loss, partial enumeration, stale data, and required resynchronization stay visible. An automatically acquired fresh baseline restores a view, not the events missed before it. Manual `r`/refresh bindings provide an explicit reread where supported.

The observation panes bound retained records to 8,192 and encoded data to 8 MiB, with additional per-record/field bounds. Packages, Files, Processes, and diagnostic history have their own ownership and limits; those limits are not a total process RSS guarantee. The process forest covers the committed input, while only visible rows are formatted. Expanding a tree or searching loaded data can still cost work proportional to the loaded dataset.

Package management keeps only the active bounded page in the console, requesting 50 rows per page and enforcing a retained workspace ceiling of **512 rows / 1 MiB**. Catalogue/update search and continuation ownership live in the SDK/Broker. The transient catalogue cache and owner-retained job receipts are separate from diagnostic History; neither is a durable fleet telemetry store.

The broker adds its own page, snapshot, worker, subscription, journal, response-byte, and native-resource bounds. Lower negotiated bounds win. Defaults and detailed tradeoffs belong in the broker's [runtime](https://github.com/omniviewdev/systems-broker/blob/main/docs/runtime.md), [performance](https://github.com/omniviewdev/systems-broker/blob/main/docs/performance.md), and [history](https://github.com/omniviewdev/systems-broker/blob/main/docs/history.md) references. Broker benchmarks are not console benchmarks. No console latency, CPU, memory, or fleet-scale guarantee is made here.

Closing a session cancels display/collection work and closes the transient Broker, authentication resources, and jump route. Remote deployment cleanup is best effort. Forced termination, host failure, or blocked native work can prevent prompt or complete cleanup. Cancellation does not undo submitted service jobs or process signals, and it does not cancel a durable-owner package write. Reconnect to the same owner for read-only receipt lookup, not resubmission.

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
| `not granted` in Processes, Services, Logs, Disks or Interfaces | The view names the missing grant. Add the profile field (or `--local` flag) from the grants table and reconnect. Nothing was requested. |
| `unavailable (absent)` | The broker did not report that value; it is not zero. Check the selected row's `d` evidence and the probe's capability. |
| Service action unavailable | Launchd control is not implemented. For systemd, Enter to inspect the exact unit, then check separate action grants and native permission. Never substitute a main-PID signal. |
| Service outcome unknown | Do not automatically retry. Inspect native state again; the first submission may already have had effects. |
| Unsupported package inventory | Check dpkg/APK database access or Homebrew prefix discovery and metadata access. Only an absent default dpkg database selects APK; denial/malformed evidence does not. No package command or RPM/Windows fallback runs. |
| No Available catalogue rows | Grant `--local --package-catalogue` or saved `allow_catalogue`, select `f`/`c`, then explicitly press `r`. Search and source selection never fetch data. |
| Native update query unavailable | In Updates, select an exact provider with Enter, then check the already-running owner, separate query policy, and reviewed native profile. A socket or catalogue grant alone cannot run Homebrew. |
| Formula upgrade unavailable | Read Enter evidence for the exact native selection and policy. Casks, pinned/HEAD targets, incomplete selection proof, unknown profiles, and missing upgrade grants do not authorize apply. |
| Package submission possibly reached owner | Do not submit again. Jobs `l` reads the original in-session attempt key/digest; after reconnect, `r` lists retained receipts from the same owner/store. `NOT_FOUND` never proves safe replay. |
| Package storage evidence lost | Keep recovery read-only. Unknown target/native/verification evidence cannot be rebuilt from catalogue or installed-name matches. Do not delete owner state or switch owners to bypass the barrier. |
| Completed package job still reports unknown effects | Read native exit, drainage, verification, output loss, and continuing effects separately. A verified requested version does not prove application health or cessation of independent script effects. Do not infer safe replay or request cleanup from the success label. |
| History unavailable | Open Diagnostics Health first. Evicted source history still requires a new baseline, not reconstruction. |
| Trace access but no events | Expected: this console has no active tracing policy. Availability alone never starts collection. |
| Empty, partial, stale, or lost data | Inspect capabilities, source, age, limitations, and continuity. Refresh deliberately; do not infer healthy absence. |
| `RESOURCE_EXHAUSTED` on operation admission | The connection reserves receive-window and request bytes before admitting work. Close or consume owned operations; do not treat exhaustion as missing native data or silently retry. |
| Terminal size warning | Enlarge the terminal. Confirmations remain unavailable until their safety context can be shown. |

For design sources, see [research](research.md). For build commands, CI, and unsigned artifact integrity, see [packaging](packaging.md).
