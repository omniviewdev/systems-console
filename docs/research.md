# UX and implementation research

Six parallel Sol research slices covered framework APIs, SSH profiles, process trees, filesystem browsing, services/packages, and navigation/demo capture. Sources started with [awesome-go console UIs](https://github.com/avelino/awesome-go#advanced-console-uis), [DevOps tools](https://github.com/avelino/awesome-go#devops-tools), and [file handling](https://github.com/avelino/awesome-go#file-handling). Listings are discovery, not compatibility or performance proof.

## Selected foundation

Use [Bubble Tea v2.1.1](https://github.com/charmbracelet/bubbletea/releases/tag/v2.1.1), [Bubbles v2.2.1](https://github.com/charmbracelet/bubbles/releases/tag/v2.2.1), and [Lip Gloss v2.1.0](https://github.com/charmbracelet/lipgloss/releases/tag/v2.1.0), with Go 1.27.4. All three are MIT-licensed. Tea v2.1.1 includes the terminal-size allocation security fix; do not substitute an older release or moving main. Imports use `charm.land/.../v2`.

Use key bindings, help, text input, spinners, and bounded detail viewports. Large process and remote-directory tables use original visible-row rendering, not whole-tree strings clipped afterward. Stock Bubbles trees, Lip Gloss tables, and several application tables eagerly rebuild loaded content. This is a source-based design decision, not a benchmark claim. Wish is an SSH server framework, not our outgoing client transport.

## Inspected references

Selected repositories were cloned into ignored `.research/` for source inspection. No third-party application scripts were executed, no collectors were imported, and no assets were copied.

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
- Status includes freshness, partial coverage, loss/resync, denied policy, and unavailable native facilities. Unknown values are not healthy zeroes.
- SSH discovery reads files only. It never evaluates Match exec, ProxyCommand, DNS or connectivity checks to populate a picker. Unsupported selected-config semantics fail clearly rather than being ignored.
- Native service job submission and terminal completion are different states. Unknown outcome after disconnect must not trigger an automatic retry.
- Package viewing is offline installed/database observation, not update advice, refresh, repair, install, or removal.

## Real demonstration

Use [VHS](https://github.com/charmbracelet/vhs) as development tooling to record the actual application against an isolated real broker target. Record only disposable host/key/fixture data. Wait for visible states rather than fixed sleeps alone. Keep the tape and reproduction instructions with the generated GIF. Do not fabricate frames or substitute a mocked dashboard.
