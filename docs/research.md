# UX and implementation research

The research covers framework APIs, SSH profiles, process trees, filesystem browsing, services/packages, navigation, and real demo capture. Initial discovery used [awesome-go console UIs](https://github.com/avelino/awesome-go#advanced-console-uis), [DevOps tools](https://github.com/avelino/awesome-go#devops-tools), and [file handling](https://github.com/avelino/awesome-go#file-handling). Listings are discovery, not compatibility or performance proof.

## Selected foundation

Use [Bubble Tea v2.1.1](https://github.com/charmbracelet/bubbletea/releases/tag/v2.1.1), [Bubbles v2.2.1](https://github.com/charmbracelet/bubbles/releases/tag/v2.2.1), and [Lip Gloss v2.1.0](https://github.com/charmbracelet/lipgloss/releases/tag/v2.1.0), with Go 1.27.4. All three are MIT-licensed. Tea v2.1.1 includes the terminal-size allocation security fix; do not substitute an older release or moving main. Imports use `charm.land/.../v2`.

Bubbles supplies reusable interaction components such as text input and key bindings; Bubble Tea owns serialized updates and asynchronous commands; Lip Gloss supplies styling. Large process and remote-directory tables use original visible-row rendering rather than constructing a whole formatted dataset and clipping it afterward. That is a bounded-work design choice, not a benchmark claim. Wish is an SSH server framework, not the outgoing client transport.

## Compact workspace references

The first native recording exposed too much permanent explanation and too little working space. The redesign puts data first: three application chrome rows, framed tables, a clear selection, and context-sensitive inspectors. Key manuals move behind `?`; longer provenance explanations use explicit diagnostics or technical detail. Partial/stale/gap indicators and exact confirmation targets stay visible.

Two primary visual references inform that layout:

| Reference | Design lesson | Boundary |
| --- | --- | --- |
| [Yazi](https://github.com/sxyazi/yazi), MIT | A spatial navigation/list/preview workspace and uncluttered selected-item focus | A layout reference only; no source, logo, assets, plugins, media previewers, or mutation behavior is copied or imported. |
| [btop](https://github.com/aristocratos/btop), Apache-2.0; [primary screenshot](https://github.com/aristocratos/btop/blob/main/Img/normal.png) | Dense framed resource panels, readable native values, restrained chrome, and compact process rows | A visual reference only; no collector, chart history, code, artwork, or feature-parity claim is inherited. |

These references are not dependencies. Systems Console remains an original Bubble Tea application using its existing typed native broker. Similar panel geometry does not establish the same platform support, performance, filesystem authority, or monitoring features.

### Applied compact layout

- The root reserves one target row, one navigation row, and one short status/help row. At 80 × 24, that leaves a 78 × 21 pane body.
- Overview places a full-width CPU history panel and per-core bars above Memory and compact Host/Load facts. Host and Load share a lower card at 80 × 24 and use separate tight cards beside Memory at 120 × 40. Default Host facts stay limited to hostname, OS/architecture, kernel, and uptime; technical identity/source/delivery/sequence/time require Enter detail.
- CPU and memory charts each retain at most 120 real observations with broker timestamps, using lazy Overview-only storage and no additional polling, RPC, or subscription. The first CPU delta stays undefined. Gaps, invalid native values, and source/session/subscription changes reset affected history. History is never prefilled or extrapolated. Visual references do not establish data history.
- Processes keeps one dense forest table at 80 × 24. Explicit detail becomes a focused inspector; wider terminals keep the forest beside it. Moving selection does not request sensitive enrichment.
- Files keeps the directory beside selected metadata/explicit preview at 80 × 24. Wider bodies add a Locations sidebar; smaller bodies stack or collapse detail. Movement reads metadata only; content still requires an explicit open and separate permission.
- Services keeps loaded units visible with a side inspector or bottom drawer. Enter shows compact verified unit facts; `d` separately exposes source, coverage, generation, limitations, and operation evidence. Exact inspection and full target/action confirmation remain explicit.
- Packages uses a count/status strip and native-state table. The automatic wide sidebar or narrow Enter drawer contains selected package facts; `d` opens separate identity, revision, coverage, age, and limitation diagnostics. Filtering and refreshing remain read-only.
- Network, Identity, Capabilities, and Diagnostics use framed typed tables and optional technical-detail splits. Trace access is inventory only.
- The active pane supplies its keys to the root-owned help overlay. Focused typing and confirmations keep their own keys; `Ctrl+C` stays global.

The layout is evaluated against real native sessions at 120 × 40 and 80 × 24, not inferred from a successful compile. The [usage guide](usage.md) records actual controls and fallback behavior; the [acceptance ledger](acceptance.md) records what was exercised.


## Inspected implementation references

Selected repositories were cloned into ignored `.research/` for source inspection. No third-party application scripts were executed, no collectors were imported, and no assets were copied. The visual references above are separate from these revision-pinned implementation inspections.

| Project | License / inspected revision | Keep | Do not inherit |
| --- | --- | --- | --- |
| [Bubble Tea](https://github.com/charmbracelet/bubbletea) | MIT; main `6b30ecf3280d88d949dcc916bb91fc5e9d56f667`, release pinned separately | Serialized updates, asynchronous commands, explicit view and terminal ownership | Assuming shutdown cancels command bodies |
| [bottom](https://github.com/ClementTsang/bottom) | MIT; `a5da65c6373167859188125133f6b6fcff547d7f` | Parent/child adjacency, orphan roots, contextual filtering, visible-row drawing | PID-only collapse identity; silent self/subtree metric changes |
| [k9s](https://github.com/derailed/k9s) | Apache-2.0; `170535f3fb16835ccce5827cc785a67c3953224e` | Context safety, discoverable actions, stable table selection | Kubernetes assumptions or its entire dependency graph |
| [systemctl-tui](https://github.com/rgwood/systemctl-tui) | MIT; `e03d1f0790d5fd7f4396f9d3ed13b4b230d6bb2e` | State-aware actions, explicit filters, selected identity preservation | Treating queued native jobs as completed operations; suggesting sudo |
| [pacseek](https://github.com/moson-mo/pacseek) | MIT application; `04938f42930c020dcd39b87cb625ca1387f1c653` | Package presentation and local filtering | AUR requests during installed viewing; CGO/GPL libalpm dependency |
| [sshm](https://github.com/Gu1llaum-3/sshm) | MIT; `ca556c65c5cfdd7db60415f345d253e009e90167` | Search-first host picker, source provenance, manual profiles | Lenient malformed config, silent Match skipping, background probes |
| [gh-dash](https://github.com/dlvhdr/gh-dash/tree/v4.26.3) | MIT; `e6752f8f2cf10f650d4f6e136385ba70f57d11f1` | Focus-before-global-key routing, adaptive preview placement, request IDs | Eagerly formatting every loaded table row on navigation |
| [superfile](https://github.com/yorukot/superfile) | MIT application; GPL dependencies | Clear focus, parent-child return selection, preview cancellation | Whole-directory scans, hidden access errors, external preview programs |
| [lf](https://github.com/gokcehan/lf) | MIT | Safe text presentation, directory-state ownership | Unbounded local directory reads or local paths for remote names |
| [treeview/v2](https://github.com/Digital-Shane/treeview) | GPL-3.0; `90ef55b25c507e3e2cf56c3ebdf06563354ba841` | Patterns-only hierarchy inspection | Importing or copying GPL implementation into this MIT application |

MIT notices and Apache obligations still apply to any future source reuse. A permissive top-level application license does not establish every dependency's license. Our implementation remains original; normal library dependencies are attributed separately.

## Applied interaction constraints

- Selection follows lifetime-qualified process IDs and exact native filesystem names, never changing row numbers.
- Search, forms, help, and confirmation overlays receive keys before global navigation. Enter alone does not authorize a destructive action.
- Async results carry host/session generation and view/request epochs. A late A→B→A response cannot overwrite the current view.
- Only active views own subscriptions. Disconnect and page changes cancel work and close native cursors; Tea shutdown alone is insufficient.
- Remote file lists remain native-order, incremental, and explicitly incomplete until EOF. Filters apply to loaded rows, not an unvisited directory.
- A directory owner holds its latest rotating cursor. History stores targets and selection anchors, never live tokens or file bytes.
- File preview is one bounded range, with text/hex presentation, offset and EOF. Remote ANSI, OSC, control and bidi content never reaches terminal control flow.
- Status includes freshness, partial coverage, loss/resync, denied policy, and unavailable native facilities. Unknown values are not healthy zeroes. Compact selected inspectors do not remove supporting evidence: Services/Packages use explicit diagnostics, and other domains expose on-demand technical detail.
- SSH discovery reads files only. It never evaluates Match exec, ProxyCommand, DNS or connectivity checks to populate a picker. Unsupported selected-config semantics fail clearly rather than being ignored.
- Native service job submission and terminal completion are different states. Unknown outcome after disconnect must not trigger an automatic retry.
- Package viewing is offline installed/database observation, not update advice, repository-index refresh, repair, install, or removal.

## Real demonstration

The [recording tape](demo.tape) and [capture runner](../scripts/capture-demo.sh) use [VHS](https://github.com/charmbracelet/vhs) to drive the actual application against an isolated real broker target. Use only disposable host/key/fixture data. Wait for committed visible states, decode the GIF, and inspect real frames at both target terminal sizes before publishing. A prior recording does not validate a redesigned layout. Keep reproduction instructions with the generated asset; never manufacture frames or substitute a mocked dashboard.
