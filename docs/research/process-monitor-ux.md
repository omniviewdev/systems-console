# Process metrics and monitor UX

## Decision

Keep native metrics truthful before making them attractive. Use interval CPU rates, explicit unknown values, separate global and tree ordering, and a compact selected-process dashboard. Borrow layout lessons, not collectors, code, assets, or action policy.

This is a source-only review of pinned upstream revisions and their published screenshots. No monitor was installed or executed. No builds, tests, benchmarks, or native visibility probes were run. Screenshots show upstream examples, not proof of current Systems Console behavior.

## References and actual platform scope

| Project and inspected revision | License evidence | What it establishes |
| --- | --- | --- |
| [btop][btop], `5d03929a45e0720a4c8e2d189360ff1eb9ce1731` | [Root LICENSE][btop-license] and inspected C++ file headers say **Apache-2.0**, not GPL. | README names Linux, macOS, FreeBSD, NetBSD, and OpenBSD. This review inspected Linux/macOS collectors and shared rendering/sorting/input. Other BSD collectors were not audited. Windows is a separate `btop4win` project, not evidence of this collector's Windows support. |
| [docs.rs `ktop` 0.1.10][knott-docs], repository **Tknott95/KnottTop**; published VCS revision `f8d3c00147a8252f155dc3add6ad2ecda9b8baaa` | Published [LICENSE][knott-license] says MIT. [Package metadata][knott-package] identifies the repository and archive checksum `edbe7338b8809b8700dcea120a5d3811b300c6c46a2511a9edf129e84bc3d432`; [VCS metadata][knott-vcs] pins the revision. | Linux `/proc` process monitor. Published `procfs.rs` and `main.rs` are the inspected authority. Library target documents the binary; it is not an exported process-collector SDK. No Darwin/Windows support claim. |
| [brontoguana/ktop][hybrid], `0bdb060071fcb01eec30cc40a25720ef7a7e03b9` / 1.0.17 | [Cargo manifest][hybrid-manifest] declares MIT; README agrees. This is a manifest/README declaration, not a dependency-license audit. | Different Rust monitor for **hybrid LLM workloads**. Linux `/proc` and sysfs, `sysinfo`, optional NVIDIA/AMD monitoring. Useful dual CPU-unit columns and compact dashboard; not a Darwin implementation. |
| [vladimirvivien/ktop][kube], `39f36bd1b6593cdc50e45cdefea668b62e7920a6` | Pinned [LICENSE][kube-license]: Apache-2.0. | Kubernetes API monitor for nodes/pods/containers; kubeconfig, Metrics-Server/Prometheus. A macOS client binary does not mean native macOS process collection. README/scope only inspected. |
| [vishen/ktop][old-kube], `4a279afd21cfe6520909758e3c7a3805c6334602` | Pinned [LICENSE][old-kube-license]: MIT. | Another Kubernetes container-metrics tool. Namespace/pod/container filtering and resource requests/limits are not host PID metrics. README/scope only inspected. |

These names are not interchangeable. In particular, `docs.rs/ktop/latest` does **not** document brontoguana's hybrid monitor or either Kubernetes tool.

## Native metric contract

### CPU: rates need correct units and process lifetime

**Material Darwin finding:** `proc_pidinfo(pid, PROC_PIDTASKINFO, ...)` returns `pti_total_user` and `pti_total_system` in **Mach timebase units**, not already nanoseconds. XNU `fill_taskprocinfo` directly assigns `recount_times_mach` values; `recount.h` explicitly labels the underlying time unit. The inspected Apple revision is `f6217f891ac0bb64f3d375211650a4c1ff8ca1ea` (`xnu-12377.1.9`). [Assignment][apple-task], [unit definition][apple-recount].

Convert the native accounting units with overflow-safe rational arithmetic; do not truncate a numerator/denominator ratio before multiplication. Broker's accepted Darwin collector uses the public 64-bit `hw.tbfrequency` hardware frequency ABI, tied to the kernel accounting clock. A caller's `mach_timebase_info` is not automatically interchangeable under translation: Rosetta may expose a translated caller clock. See the [native metric contract and pinned XNU evidence](https://github.com/omniviewdev/systems-broker/blob/main/docs/metrics.md#darwin-units-abi-and-visibility). btop initializes a timebase factor with integer `numer / denom` and derives process rate against host CPU tick deltas; neither implementation detail is a formula to copy.

For the broker contract, use:

- `CpuCores = delta(user_ns + system_ns) / monotonic_elapsed_ns`.
- Display `CPU % = 100 * CpuCores`; one busy logical core is 100%. Multi-threaded values may exceed 100%.
- A host-capacity percentage is a different metric: divide by a valid same-host logical-CPU count and label it separately.
- First sample, missing counters, reset, PID reuse, source/host/boot change, and invalid elapsed time mean **unknown**, not 0%.
- Key baselines/history by full process lifetime and host/boot/source identity. A PID alone is insufficient. Bound and evict retained state.

This is a recommended Systems contract, not a claim that upstreams all implement these rules. KnottTop checks PID plus start time and derives core-scaled rate from `/proc/stat` aggregate delta divided by core count, but uses zero for initial/unusable windows. Its CPU/process/string caps are explicit. [Published sampler][knott-procfs].

brontoguana's scanner computes `100 * delta(utime + stime) / CLK_TCK / elapsed_seconds` using `Instant`, then smooths with 65% previous / 35% new. Its table distinguishes **Core %** from **CPU %** (`Core % / num_cpus`). That labeling is useful; silently smoothing broker data is not. Baselines there are PID-keyed and missing/initial data becomes zero, so do not inherit its lifecycle/unknown semantics. [Scanner][hybrid-system], [columns][hybrid-ui].

### API/support matrix: availability is not universal visibility

| Host | Native CPU and identity | Memory definition | Visibility and evidence boundary |
| --- | --- | --- | --- |
| Linux | `/proc/PID/stat` user/system ticks; `_SC_CLK_TCK` converts ticks to seconds; start time distinguishes lifetimes. | `stat` RSS pages × native page size. `smaps` can provide more precise resident/proportional detail at higher collection cost. | Procfs mount options (`hidepid`), namespaces, permissions, and process exit restrict observations. Kernel [procfs documentation][linux-proc] and inspected [btop Linux process code][btop-linux] support these definitions; no Linux runtime proof here. |
| macOS | `proc_pidinfo` task counters require Mach-time conversion; BSD process info carries start time. Verify complete native ABI return size before consuming a struct. | `pti_resident_size` and `pti_virtual_size` are **bytes**. RSS is not `ri_phys_footprint`, private memory, or Activity Monitor's differently defined memory column. [Header][apple-header], [task/rusage filling][apple-task]. | XNU checks task-info access against same UID unless caller has `PRIV_GLOBAL_PROC_INFO`; MAC policy also applies. PID enumeration can succeed while task CPU/RSS/thread metrics fail. Keep row identity and mark unavailable fields unknown. [Policy][apple-policy]. Source inspection only; no all-process visibility claim. |
| Windows | `GetProcessTimes` returns summed thread user/kernel durations in **100-nanosecond units**, plus creation time. Multiply duration counters by 100 for nanoseconds. | `GetProcessMemoryInfo` / `WorkingSetSize` is current working-set **bytes**, not commit charge or private bytes. | Calls require appropriate process-query access and can fail. [CPU API][windows-cpu], [memory API][windows-memory-api], [memory fields][windows-memory]. Official API documentation only; no Windows execution or upstream Windows implementation audit. |

Do not “fix” denied native fields through elevation, subprocess parsing, or fabricated zeroes. A successful PID list is not a complete metrics snapshot.

Memory percent additionally needs a valid same-host denominator. btop's macOS denominator is `hw.memsize`; Linux uses `MemTotal`. Its macOS host “used” memory is `(active_count + wire_count) * pageSize`, whereas Linux uses total minus available memory. Those are not identical accounting definitions. Keep **RSS bytes** as the selected process's primary value; only show a labeled percentage when its denominator and identity are known. [macOS collector][btop-mac], [Linux collector][btop-linux].

brontoguana displays “Used” as `max(RSS - statm.shared, 0)` and “Shared” separately. Linux `statm.shared` means resident file/shmem-backed pages; subtraction does **not** establish unique/private ownership. Do not rename RSS to “private” or add process RSS values into a host-used total. [Hybrid columns][hybrid-ui], [kernel definitions][linux-proc].

## Ordering: global ranks and trees answer different questions

- btop's **cpu direct** sorts interval `cpu_p`. **cpu lazy** primarily sorts cumulative `cpu_c`, then promotes some hot processes. It is deliberately not a strict instantaneous ranking. Reverse is explicit. [Sorter][btop-sort], [configuration descriptions][btop-config].
- btop tree sorting operates on roots and sibling groups. Folding can aggregate descendant CPU/memory/thread values; `proc_aggregate` also changes aggregation. Copying that behavior would make “CPU” change meaning when a branch folds. [Tree generation][btop-sort].
- KnottTop has a cleaner reference for this contract: flat mode sorts all matching process indices at depth zero; tree mode builds adjacency, sorts roots and each sibling list, then traverses with an explicit stack. [Published UI source][knott-main].

**Apply here:** expose metric, direction, and **Tree/Flat** together. Flat means globally ranked matching processes. Tree preserves ancestry and orders roots/siblings by their **own** metric, not subtree sums. Sort the complete current bounded snapshot, not only visible rows. Put unknown values last in either direction. Use stable lifetime-qualified identity ties, and preserve selected identity across reordering. Collapsing must not change metric definitions. These are recommended behavior, not a parity claim.

## Rich inspector without a text wall

The inspected [btop main screenshot][btop-screen] already shows selected-process CPU history, current CPU value, state/elapsed/parent facts, a one-line memory trend, and memory bytes **above a still-visible process list**. The rendering code reserves roughly eight detail rows, uses a dedicated CPU graph region, and drops optional fact columns as width shrinks. Process width consumes remaining terminal width, not a fixed 80-column canvas. [Detail/layout source][btop-draw].

Useful transfer:

1. Default selected card: name/PID/state badge; CPU value plus meter/history; RSS bytes plus trend; threads. Keep table navigation active.
2. Use width for data: side inspector when genuinely roomy; compact drawer/stack at 80×24. Preserve process rows rather than permanent explanatory paragraphs.
3. Put IDs, source/boot/host, counter details, limits, policy, executable and arguments behind explicit diagnostics/detail. Do not inherit btop's automatic command-line exposure or signal authority.
4. Render only real bounded samples. Label graph scale; CPU can exceed 100%. Missing samples remain gaps, not interpolated health. Reset history on identity discontinuity; do not prefill an empty chart.
5. Preserve numeric meaning independently of color. btop gives selected/followed rows foreground/background priority over utilization gradients. Use contrast and labels for unknown/stale/exited states, not “green = healthy.” [Row rendering][btop-rows].

Important upstream differences: btop clamps selected CPU graph samples to 100%, although numeric multi-core CPU can exceed it. Tiny row activity is visually raised to 5, and per-row graphs disappear after repeated near-zero observations. Its Darwin task-info failure path sets memory/threads to zero and retains the CPU baseline. These are **not** acceptable missingness or graph semantics for this contract. [macOS collector][btop-mac], [row rendering][btop-rows].

KnottTop bounds host CPU/memory history to 96 samples; brontoguana bounds history to 300 and supports lower-churn compatibility rendering. Both demonstrate that rich panels need bounded state, not unbounded histories. brontoguana's [screenshot][hybrid-screen] makes separate CPU/memory ranking tables immediately legible, but duplicates rows and consumes more space than one sortable process table. Neither screenshot proves usable 80×24 process inspection. [KnottTop UI][knott-main], [hybrid app][hybrid-app].

## Focus and help

btop's [help screenshot][btop-help-screen] uses aligned **Key / Description** columns in a centered framed overlay over visible, dimmed application content. The pinned image still labels itself v0.9.0; current behavior comes from source, not that old image. Current `helpMenu` bounds height, pages long content, and closes on Esc **and several other keys**; it assumes at least 80×24. [Help source][btop-help].

Adopt the readable modal structure, not fixed geometry or broad dismissal keys. For Systems Console, group structured key/action bindings, bound both dimensions, paginate/scroll when necessary, keep the application visible, and make **Esc dismiss help without quitting or activating underlying actions**. Help is a root overlay across all nine destinations, not a new inspector focus trap.

Input precedence is concrete upstream practice: btop separates filtering from normal global keys; KnottTop routes confirmation → signal palette → spotlight before normal navigation; brontoguana handles theme-picker Esc before global Esc-to-quit. [btop input][btop-input], [KnottTop UI][knott-main], [hybrid app][hybrid-app]. Apply that principle explicitly: typing/confirmation owns its keys; observational inspection does not seize arrows or pane switching; explicit scrolling focus has a visible Esc/Tab return. Enter must not silently turn an inspector into an inescapable key sink.

## Proof required after integration

Not performed by this research task:

- Compare broker deltas with controlled same-user CPU work, including multi-core >100%, and an allocated/touched memory workload. Check first sample, reset/PID reuse, pause/gap, and denied foreign-PID fields without elevation.
- Exercise global CPU/memory/name ranks versus sibling-only tree ranks; preserve identity through refresh and direction changes. Confirm unknown-last ordering and unchanged values after folding.
- Inspect actual TUI at 80×24, 120×40, and very wide geometry. Confirm visible rows, full-width use, bounded real history, explicit diagnostics return, and no native private data in committed captures.
- Open help in all nine destinations; resize and page it; dismiss with Esc. Verify Enter → arrows → Esc/Tab → next row and numeric pane switching where appropriate. Never execute a service/process mutation for navigation proof.

[btop]: https://github.com/aristocratos/btop/tree/5d03929a45e0720a4c8e2d189360ff1eb9ce1731
[btop-license]: https://github.com/aristocratos/btop/blob/5d03929a45e0720a4c8e2d189360ff1eb9ce1731/LICENSE
[btop-mac]: https://github.com/aristocratos/btop/blob/5d03929a45e0720a4c8e2d189360ff1eb9ce1731/src/osx/btop_collect.cpp#L658-L707
[btop-linux]: https://github.com/aristocratos/btop/blob/5d03929a45e0720a4c8e2d189360ff1eb9ce1731/src/linux/btop_collect.cpp#L3095-L3520
[btop-sort]: https://github.com/aristocratos/btop/blob/5d03929a45e0720a4c8e2d189360ff1eb9ce1731/src/btop_shared.cpp#L104-L258
[btop-config]: https://github.com/aristocratos/btop/blob/5d03929a45e0720a4c8e2d189360ff1eb9ce1731/src/btop_config.cpp#L125-L150
[btop-draw]: https://github.com/aristocratos/btop/blob/5d03929a45e0720a4c8e2d189360ff1eb9ce1731/src/btop_draw.cpp#L1814-L2028
[btop-rows]: https://github.com/aristocratos/btop/blob/5d03929a45e0720a4c8e2d189360ff1eb9ce1731/src/btop_draw.cpp#L2047-L2165
[btop-screen]: https://github.com/aristocratos/btop/blob/5d03929a45e0720a4c8e2d189360ff1eb9ce1731/Img/normal.png
[btop-help-screen]: https://github.com/aristocratos/btop/blob/5d03929a45e0720a4c8e2d189360ff1eb9ce1731/Img/help-menu.png
[btop-help]: https://github.com/aristocratos/btop/blob/5d03929a45e0720a4c8e2d189360ff1eb9ce1731/src/btop_menu.cpp#L1742-L1789
[btop-input]: https://github.com/aristocratos/btop/blob/5d03929a45e0720a4c8e2d189360ff1eb9ce1731/src/btop_input.cpp#L216-L345
[knott-docs]: https://docs.rs/ktop/0.1.10/ktop/
[knott-package]: https://crates.io/api/v1/crates/ktop/0.1.10
[knott-vcs]: https://docs.rs/crate/ktop/0.1.10/source/.cargo_vcs_info.json
[knott-license]: https://docs.rs/crate/ktop/0.1.10/source/LICENSE
[knott-procfs]: https://docs.rs/crate/ktop/0.1.10/source/src/procfs.rs
[knott-main]: https://docs.rs/crate/ktop/0.1.10/source/src/main.rs
[hybrid]: https://github.com/brontoguana/ktop/tree/0bdb060071fcb01eec30cc40a25720ef7a7e03b9
[hybrid-manifest]: https://github.com/brontoguana/ktop/blob/0bdb060071fcb01eec30cc40a25720ef7a7e03b9/ktop-rs/Cargo.toml
[hybrid-system]: https://github.com/brontoguana/ktop/blob/0bdb060071fcb01eec30cc40a25720ef7a7e03b9/ktop-rs/src/system.rs#L69-L200
[hybrid-ui]: https://github.com/brontoguana/ktop/blob/0bdb060071fcb01eec30cc40a25720ef7a7e03b9/ktop-rs/src/ui.rs#L824-L866
[hybrid-app]: https://github.com/brontoguana/ktop/blob/0bdb060071fcb01eec30cc40a25720ef7a7e03b9/ktop-rs/src/app.rs
[hybrid-screen]: https://github.com/brontoguana/ktop/blob/0bdb060071fcb01eec30cc40a25720ef7a7e03b9/screenshot.png
[kube]: https://github.com/vladimirvivien/ktop/blob/39f36bd1b6593cdc50e45cdefea668b62e7920a6/README.md
[kube-license]: https://github.com/vladimirvivien/ktop/blob/39f36bd1b6593cdc50e45cdefea668b62e7920a6/LICENSE
[old-kube]: https://github.com/vishen/ktop/blob/4a279afd21cfe6520909758e3c7a3805c6334602/README.md
[old-kube-license]: https://github.com/vishen/ktop/blob/4a279afd21cfe6520909758e3c7a3805c6334602/LICENSE
[apple-task]: https://github.com/apple-oss-distributions/xnu/blob/f6217f891ac0bb64f3d375211650a4c1ff8ca1ea/osfmk/kern/bsd_kern.c#L1063-L1114
[apple-recount]: https://github.com/apple-oss-distributions/xnu/blob/f6217f891ac0bb64f3d375211650a4c1ff8ca1ea/osfmk/kern/recount.h#L135-L190
[apple-header]: https://github.com/apple-oss-distributions/xnu/blob/f6217f891ac0bb64f3d375211650a4c1ff8ca1ea/bsd/sys/proc_info.h#L133-L158
[apple-policy]: https://github.com/apple-oss-distributions/xnu/blob/f6217f891ac0bb64f3d375211650a4c1ff8ca1ea/bsd/kern/proc_info.c#L2183-L2197
[linux-proc]: https://www.kernel.org/doc/html/latest/filesystems/proc.html
[windows-cpu]: https://learn.microsoft.com/en-us/windows/win32/api/processthreadsapi/nf-processthreadsapi-getprocesstimes
[windows-memory-api]: https://learn.microsoft.com/en-us/windows/win32/api/psapi/nf-psapi-getprocessmemoryinfo
[windows-memory]: https://learn.microsoft.com/en-us/windows/win32/api/psapi/ns-psapi-process_memory_counters
