# Acceptance ledger

Acceptance means observed behavior, not a compiled interface, a configured workflow, or a generated recording. This ledger distinguishes native execution from cross-platform analysis and preserves failed scenarios until their fixes are exercised.

## Source and toolchain

- Standalone module: `github.com/omniviewdev/systems-console`, Go **1.27.4**.
- Real pinned dependency: `github.com/omniviewdev/systems-broker` at immutable `v0.1.1-0.20261116084010-bf5ed8db0ace`; earlier evidence below retains its own preceding Broker checkpoint.
- Console core milestone: `ea64f5b`; native package capture checkpoint: `f68526b`. Historical checks below retain their original scope.
- No production module replacements or neighboring workspace. The temporary integration workspace was removed; standalone immutable-dependency checks passed.
- Golden maratori configuration, golangci-lint **v2.15.0**, performance checks and field alignment enabled. No new rule exceptions or `nolint` directives were added during cleanup. Private-state tests use the baseline's existing conventional `_internal_test.go` allowance.

## Observed checks

| Surface | Observation | Scope limit |
| --- | --- | --- |
| Darwin arm64 | All standalone `go test -race ./...` packages passed; whole-module golden lint reported zero issues | Native Apple arm64 workstation, not every macOS version or Intel runtime |
| Linux arm64 | All native Docker race suites passed; whole-module golden lint reported zero issues | Container kernel/user namespace differs from the SSH VM |
| Windows arm64 | Whole-module golden cross-platform analysis reported zero issues | Cross-platform analysis is not native Windows execution |
| Packaging | Three Python packaging regressions passed; all six real pinned broker binaries and manifests built | Unsigned integrity metadata does not authenticate a publisher |
| Offline distribution | Six console archives, dependency-source archive, and checksum record built; extracted Darwin arm64 archive committed native host metrics, quit normally, and removed its staged broker | Other archive targets were built, not runtime-tested |
| Visible-row bound | A million-record logical dataset rendered only the bounded visible rows under extreme terminal dimensions | Regression of bounded formatting, not a frame-rate benchmark |


The repository's `make check` also passed with its own pinned lint tool: format check, zero-issue golden lint, all race suites, three packaging tests, and native build. The offline PTY harness initially misclassified the short interval between terminal EOF and child reaping as a shutdown timeout; waiting for the child after EOF fixed the harness. No application shutdown change was needed.
Hosted CI is configured, not claimed to have passed. It requires an organization-approved read-only `SYSTEMS_BROKER_READ_TOKEN` for the private broker dependency. Do not upload an administrator's broad token or interpret a private development checkpoint as a public release.

## Native management dependency proof

An isolated Ubuntu arm64 VM used QEMU HVF, two vCPUs, 2 GiB RAM, and a loopback-only SSH forward. The non-root account had an ephemeral fixture key, pre-pinned host trust, no password authentication, no sudo grant, and no host filesystem shares.

The actual SDK scenario read **663 native dpkg records over three LIST pages**, verified installed `dpkg` version `1.22.6ubuntu6.6` and `arm64`, observed an approved harmless systemd restart as `SUBMITTED` / `SUCCEEDED` / `done`, distinguished native permission rejection from broker policy denial, discovered exactly one explicit filesystem root, and completed owned-session cleanup. One fixture run took **353 ms**; this is not a throughput benchmark. See the broker's [source-recorded evidence](https://github.com/omniviewdev/systems-broker/blob/main/docs/evidence/console-management-native-arm64.json).

This is SDK/backend proof. It does not substitute for terminal interaction with the console.

## Runtime defects discovered before recording

### Foreign observation views canceled the active subscription

The first actual VHS run authenticated and connected to the native VM, then displayed `context canceled` before receiving its first Overview snapshot. No GIF was promoted. The root correctly forwards asynchronous messages to inactive owners for cleanup, but the five observation destinations share one message type. A foreign destination rejected the active owner's message and closed its subscription.

The repaired invariant is ownership before staleness: ignore another destination's messages entirely; dispose only stale resources belonging to this destination. A real SDK transport regression covers fanout, continuation and stale-owner cleanup. The actual remote terminal then committed 15 Overview rows with honest partial native coverage.

### Root-owned test aliases bypassed the intended trust-path rule

Native Linux tests execute as UID 0 inside the isolated container. The POSIX trust-alias helper accepted arbitrary root-owned symlinks whose targets and parents were root-owned and nonwritable. That unintentionally included the directory/ancestor symlink fixtures. Native system aliases such as Darwin `/var` need a narrow platform-specific rule, not a general root-owned alias exemption.

The fix now permits only the three exact native Darwin aliases (`/etc`, `/tmp`, `/var`) with trusted held paths. Linux accepts no such exemption. Native Linux and Darwin regressions passed.

### Windows static analysis exposed error-style drift

Six Windows-only SSH errors began with `Windows`. Error text now follows the unchanged lower-case rule without changing native DACL, named-pipe, or trust policy behavior. Whole-module Windows arm64 analysis passed with zero issues.

## Terminal recording gate

The current actual recording passed full FFmpeg decoding: **57.44 seconds**, **1280 × 1100**, **1,653,801 bytes**, from a real **120 × 40** PTY. It shows native resource histories, process, filesystem, service and package views, help and palette interaction, and Ctrl+C returning to the shell prompt. The recorder owner reviewed all twelve stages; the integration owner independently inspected decoded Overview, filesystem, package and shell-exit frames. Native partial coverage, clock uncertainty and stale observations remain visible. The final GIF's SHA-256 is `489768d6e7c6d5293bf7e7f26e608b3f039ab5a13ee84ce7ef96d53703eb0413`.

`docs/demo.tape` and `scripts/capture-demo.sh` drive the actual executable and an explicitly supplied private capture profile. The profile allows only the isolated loopback SSH host, a single read-enabled demo root, and the harmless demo unit's restart action. It disables ambient agent selection, process control, certificate/hop configuration, and ambient SSH discovery.

The recorder must wait for real committed states, preserve failures rather than manufacture frames, decode the resulting GIF, and expose representative frames for visual inspection. A missing or failed recording is not an accepted demo. The README must not link an ungenerated GIF.

## Boundaries that remain deliberate

Filesystem browsing is read-only: bounded global Name order, explicit Native streaming and separately granted cheap hints or bounded Live reconciliation. Previews need independent content permission. File edits, arbitrary commands and package transactions are not hidden features. Native Windows filesystem/observation execution remains unverified; older telemetry acceptance does not promote it.

## Application-first UI revision

The revised workspace replaces permanent instructional paragraphs with compact chrome, framed data displays, selected-item inspectors, and explicit help/diagnostics. The first redesigned native prototype still exposed protocol metadata and limitation prose in several inspectors; those screens were rejected before recording acceptance and revised again.

Observed verification for this revision:

- Native Darwin arm64 race suites passed for the application, shared UI, and all five pane packages, including native subscription fanout, filesystem cursor/read ownership, process lifetime qualification, service confirmations, package state, and responsive geometry.
- Whole-module golden lint reported **zero issues** with the existing performance and style rules. No new lint exceptions or configuration waivers were added.
- Eight separate native SSH manager sessions passed actual PTY-size checks, full recording decode, and return-to-shell waits: Processes, Files, Services, and Packages at **120 × 40** and **80 × 24**. The integration owner inspected representative decoded frames at both sizes.
- Two additional native Overview sessions passed at those same sizes. The inspected frames contained **five valid CPU deltas** and **six native memory observations**, covering approximately eight seconds of actual sampled time. Idle graphs remained honestly flat; no workload, sample history, or dashboard records were fabricated.
- CPU and memory histories retain at most **120 samples per metric**, allocate only for Overview, and reset for gaps, invalid samples, source changes, and session changes. Plot coordinates use native observation timestamps; history rendering does not prefill or extrapolate missing samples.
- Filesystem content still requires an explicit open and an independent root content grant. Ordinary service/package inspectors show native facts; `d` opens their technical diagnostics. Process and service authority, generation/lifetime checks, native permission, and explicit confirmations remain unchanged.

These are interactive-client and fixture observations, not throughput benchmarks or new Windows runtime acceptance. The final demo capture uses the same reviewed layout and real target; its asset details are recorded in the terminal-recording section above.

`make release VERSION=dev` rebuilt all six redesigned console distributions, the dependency-source archive, and checksum record. These remain unsigned development artifacts, not native runtime proof on every target. After final recording acceptance, the owned VM stopped; its SSH listener and open disk were confirmed absent, and its ephemeral image, seed, key, trust file, and private profile were removed.

## Plain local Darwin follow-up

The prior small remote fixture did not cover a normal desktop process population. A real `--local` report exposed a byte-credit/frame-count mismatch: the transport could authorize more small batches than its eight-frame receive queue held. The shared v1 transport now limits unacknowledged frames without changing wire version or inflating that queue. SDK `RecvBatch` preserves ordered events and bounds draining; the process pane rebuilds its forest once per drain instead of once per update chunk.

The published dependency and adjacent broker artifacts were then exercised by actual `dist/systems-console --local` without a broker or root override. Native application proofs covered **240 × 60** and **80 × 24** PTYs, **1,233–1,253 loaded processes**, repeated committed updates, real launchd scopes/PIDs, and **439 Homebrew installation-metadata entries**: 426 formula kegs and 13 casks. No receive-queue exhaustion appeared. All twelve successful clips decoded and returned normally to the shell with exit zero and empty stderr. The integration owner inspected native process, Home, launchd, cask and directory frames.

Default Home browsing opened **128 actual metadata entries** with `MORE`, not a claim of an exhaustive or atomic directory snapshot. No existing file contents were opened. These local-only grants authorize read-only browsing and bounded previews; explicit `--root` replaces them and `--no-filesystem` disables them. Remote profiles and SDK defaults still receive no implicit filesystem authority.

Launchd support is public-native, caller-scoped observation, not systemd emulation or control. Homebrew support reads installed receipts without executing Ruby, package commands, updates or network refresh. Native partial states remain visible. See [privacy-safe native UI evidence](evidence/local-darwin-console.json) and [separate SDK profiling evidence](https://github.com/omniviewdev/systems-broker/blob/main/docs/evidence/local-darwin-performance.json). Profiling does not establish Console frame rate or a native collector speedup.

## First management-plan implementation milestone

The standalone Console consumes published SDK package inspection and `FilesystemDirectory` ownership, not a production replacement or copied frontend collector. Package inventory stays cheap; Enter performs one explicit selected GET for bounded native metadata and description. Native kind is a backend field, not an installation-ID parser. Late results cannot replace a different selection.

Native SDK acceptance covered three corrected runs each on Darwin arm64 and non-root Linux arm64 in an isolated cached Debian container. Each delivered 10,000 exact unique fixture names through 589 pages capped at 17 entries, stopped native requests after EOF, and completed repeatable cleanup. Dpkg exposed recorded estimate/maintainer/section; Homebrew exposed receipt flags/time/tap/manager-version where available. A missing selected cask metadata object remained unknown, not a fabricated record. The initial overstrict proof assumption and earlier count-only samples remain separate in [native evidence](https://github.com/omniviewdev/systems-broker/blob/main/docs/evidence/read-only-wave1-native.json).

Actual local TUI acceptance at 120 × 40 and 80 × 24 exercised selected formula/cask metadata, explicit scrolling, reselection clearing, directory paging/eviction/history/reopen and normal cleanup. Visual review exposed an unnecessary eviction on an empty native EOF page; the fixed window retains actual data instead. The selected partial-status label was shortened to fit the sidebar. The [UI evidence](evidence/read-only-wave1-console.json) separates initial captures from focused final-source proof and records recorder failures without counting them as acceptance.

Affected race suites, golden lint/format, pinned protobuf checks/generation and standalone builds passed locally. No new lint exception, watch/edit right, package transaction, privilege escalation or network refresh was added. The [Broker delivery ledger](https://github.com/omniviewdev/systems-broker/blob/main/docs/implementation-progress.md) lists the remaining work in all ten plans.

## Resource and navigation revision

Processes now offer explicit global CPU/RSS rankings and own-value tree ordering, preserving full selected lifetime identity. Selected inspectors use segmented meters and at most 60 real numeric observations, with unavailable gaps, expandable CPU scales, and RSS axes labeled as selected peaks rather than host percentages. Host Overview reuses the segmented meter. Technical process detail stays behind `d`.

Files defaults to the shared bounded SDK Name index, not a sorted prefix or a second native collector. `S` explicitly selects streaming Native order. Wide layout uses the allocated pane width. Services Enter inspects without taking list focus; Tab explicitly focuses details, while Esc/Tab returns. All nine destinations expose structured, columned help in a centered, scrollable, Escape-dismissable overlay.

[Build evidence](evidence/resource-ux-build.json) records affected race suites, zero-issue golden lint/format, the final real SDK pin, packaging checks, and six rebuilt development distributions. [Native resource](https://github.com/omniviewdev/systems-broker/blob/main/docs/evidence/resource-ux-native.json), [non-root Linux](https://github.com/omniviewdev/systems-broker/blob/main/docs/evidence/resource-ux-linux.json), [sorted-directory](https://github.com/omniviewdev/systems-broker/blob/main/docs/evidence/resource-ux-sorted-directory.json), and [SDK profiling](https://github.com/omniviewdev/systems-broker/blob/main/docs/evidence/resource-ux-profile.json) observations remain separate from actual terminal acceptance.

Live process testing exposed an additional native defect: an unrelated selected-detail GET erased the portable CPU watch baseline, briefly replacing measured CPU with unknown. Broker `158c10c` preserves compatible rate history for non-rate reads, including failed detail requests. Deterministic success/failure regressions and the rebuilt process suite passed; the Console pins that published fix rather than masking missing samples in the UI.

[Native navigation acceptance](evidence/resource-ux-navigation.json) covers real **80 × 24**, **120 × 40**, and **360 × 60** terminals: 27 help cases across all nine destinations, Escape/question dismissal, small-height paging, retained selection/input state, all 334 owned directory entries in natural order, Name/Native switching, full-width Files, and Units Enter/arrows/explicit detail focus/return/global navigation. All three native sessions exited normally. The recorder reviewed every help PNG and representative Files/Units stages; the integration owner independently reviewed compact help, columned process help, ultrawide Files, and compact Units return images. Private native images were not promoted to the README or published.

[Native process visual acceptance](evidence/resource-ux-process.json) covers those same three geometries using an owned two-thread, pulsed CPU workload and touched-memory growth. Actual observations reached **201.6% CPU**; accepted images show RSS growing from **33.5 to 206.0 MiB**. Fifteen GIF-derived native stages showed resource meters/history, Enter, diagnostics, Escape return, and default Overview. The integration owner independently reviewed compact and standard inspectors, the ultrawide parallel-card crop, and default Overview. Final plain `--local` used adjacent artifacts without a broker override: **zero CPU-gap frames across 35 post-Enter observations**. Fourteen selected samples arrived while help stayed open for seven seconds. Owned workloads, broker trees, sessions, helper binaries/scripts, and private GIFs were cleaned; retained screenshots remain ignored.

## Provider evidence, APK and shared previews

The Console now pins Broker `be9754a7670a` through the published module, without a workspace or replacement. [Build evidence](evidence/read-only-wave3-build.json) records affected race suites, zero-issue golden lint, unchanged strict protobuf checks, native Console build and all six rebuilt Broker targets. Earlier ledger rows retain their original platform/check scope.

Packages explicitly opens typed native provider evidence with `v`. Enter shows compact field/support columns, format, engine evidence and bounds; `d` exposes provenance, selectors and coverage notes. Read status is not field support or authority. Selected installations join provider records only by exact opaque instance ID. Missing engine versions and metadata remain unknown; explicit empty/false/zero evidence remains distinct. Linux adds command-free APK root-layer installed text, selected only when the default dpkg database is absent, never because another source is denied or malformed.

[Actual native terminal acceptance](evidence/read-only-wave3-ui.json) covers **120 × 40** and **80 × 24**. Provider testing found an input-capture defect: Enter intercepted global numeric view navigation. The repaired read-only fields and diagnostics allow direct view switches, while help Escape and `v`/Esc inventory restoration retain state. Compact field columns replace the ordinary provenance wall; technical text stays behind `d`. Both native Homebrew provider engine versions stayed unknown.

The same real terminal sizes exercised the SDK-owned selected preview lifecycle through one explicitly granted fixture root: Unicode filenames, escaped hostile names/control bytes, text and binary hex, exact 32 KiB ranges, the `@32768` tail and EOF, previous-range return, rapid abandonment followed by a valid new preview, and Escape restoration. Both fixture Console sessions exited zero and all six owned application-tree processes exited. The integration owner independently inspected representative compact/standard images and the provider-to-Process transition. Private native inventory captures are not promoted into the README.

[Native SDK acceptance](https://github.com/omniviewdev/systems-broker/blob/main/docs/evidence/read-only-wave3-native.json) additionally covers exact provider joins for **439 Homebrew**, **16 APK** and **78 dpkg** records, unrequested enrichment absence, one-time preview transfer and explicit content wiping. Linux runs used non-root cached Alpine/Debian containers with no network, read-only roots and no capabilities. These scoped samples are not a general performance benchmark or native Windows execution.

This milestone does not complete the ten management plans. Stronger provider/root/lifetime provenance, remaining Homebrew receipt/link/pin facts, exact dependency/ownership evidence, separately granted filesystem metadata watch/reconciliation, structured services/logs and common operation ownership remain in the [Broker delivery ledger](https://github.com/omniviewdev/systems-broker/blob/main/docs/implementation-progress.md). Package transactions and filesystem edits remain disabled.

## Native filesystem invalidation milestone

The Console now pins the published Broker `2e8b8133adef`, with observed immutable checksums, no replacement and no neighboring workspace. [Build evidence](evidence/filesystem-observation-build.json) records zero-issue golden lint/format in both repositories, no new waivers, strict protobuf generation checks, scoped race suites, the final standalone pin and six rebuilt Broker artifacts.

Native observation remains Broker functionality. A separate default-off `ObserveMetadata` root grant authorizes one exact immediate directory. Linux uses inotify and a verified held-descriptor procfs bridge; Darwin uses kqueue with held ancestry. The SDK owns application-version acknowledgement, ordered instance/source/sequence validation and reusable checkpoints. Console owns explicit `w`, stale presentation and deliberate `r`; it does not collect native facts, infer child deletions, watch recursively or silently reattach.

[Actual native UI acceptance](evidence/filesystem-observation-ui.json) covers real **120 × 40** and **80 × 24** terminals. Explicit `w` reaches OBSERVING, direct child changes preserve rows/metadata/cached ranges as CHANGED/STALE, and explicit `r` refreshes without restarting the established observation. Name order and lazy Native paging remain distinct. Manual stop, root/view navigation, help and ancestor move-out STOPPED state passed without hidden reattachment. Descendant-only changes did not invalidate a root-directory view.

Periodic architecture review ran before implementation, during native/authority work and across integrated native-core, protocol/SDK and Console layers. It required native-loss terminal delivery independent of DATA credit, aggregate descriptor/mark reservations and safe stale-preview admission. The range-action crash received a deterministic regression. Live testing then found Enter could discard cached stale evidence and stat against a canceled view; metadata admission now rejects that action before mutation. Rebuilt actual `<`, `>`, Enter and `i` retain cached `@32768` and item STALE at both geometries; `r` restores observed metadata. The original failure captures remain private, not erased or promoted.

The real add-target form exposes default-off observation consent at both geometries without clipping or focus traps. Esc leaves the owned profile unchanged. Saving one owned local root with observation enabled and content disabled reached OBSERVING while file contents stayed denied. Missing explicit roots and filesystem opt-out conflicts failed with specific errors. Default local mode, tested with owned replacement HOME/cwd, kept observation disabled; opt-out exposed zero roots.

[Native SDK evidence](https://github.com/omniviewdev/systems-broker/blob/main/docs/evidence/filesystem-observation-native.json) covers Darwin and non-root Linux arm64, a 10,000-entry directory, eight queued valid hints preceding terminal source loss, move-out containment, held-root rename, checkpoint invalidation and continued unary operations. CPU/heap profiling used actual native Broker/SDK work over owned in-process framed transport; scenario allocations include fixture creation and transport, not only collection. Native notification coverage remains partial.

All verifier-owned processes, terminal servers, profiles, fixtures and capture helpers were removed. Ignored private images/reports and useful profiles remain. Native Windows observation, SSH-specific observation execution, bounded reconciled deltas/deletion proofs, metadata history, content streams and conditional edits are not claimed. The [delivery ledger](https://github.com/omniviewdev/systems-broker/blob/main/docs/implementation-progress.md) retains those separate boundaries.

## Bounded Live directory reconciliation

Explicit `W` consumes the Broker's version-2 bounded names/types source. SDK owns interval validation, membership, natural ordering and epoch viewports; Console owns only bounded presentation and selection. `w` remains enumeration-free. No content, mutation, recursive, replay or automatic-restart authority follows.

Architecture review fixed source/SDK memory-charge drift, proof bookkeeping consuming candidate state, allocation before admission, lost post-scan hints and canceled waiter wake theft. Native few-file bursts initially exhausted immediate retries; fixed coalescing stays inside the original finite cycle. Budget exhaustion now remains RESOURCE_EXHAUSTED and displays LIMIT, rather than an ambiguous resync stop. A cached Live-to-cheap selection bug could attach old bytes to another row; selection changes now clear and wipe mismatched evidence.

[Actual UI evidence](evidence/filesystem-reconciliation-ui.json) covers 120×40 and 80×24 native terminals: baseline, additions/removals, same-turn bursts, natural order/full width, short SDK page fragments, exact-name selection, cached preview STALE across commits, selected removal, cheap-mode switching, active-only restart, actual Native exit, help/Escape/global navigation, native ancestor loss, LIMIT retention and bounded churn. Initial monochrome captures inherited `TERM=dumb` and `NO_COLOR=1`; corrected captures used a real true-color PTY, not image recoloring.

The same interaction exposed a separate idle-cursor defect: `S` then `r` after approximately 33 seconds left a persistent Cleanup failed status despite expiry. Authorized release now acknowledges an absent owner idempotently, atomically claims any existing close and joins its actual native completion. Strict resume/replay/root/query checks remain. A controlled real-native close regression uses `testing/synctest` to prove no early acknowledgement or early resource release. Fresh native S→r after 33.012 seconds, then Live, paging and navigation passed at both sizes without Cleanup failed.

[Native Broker/SDK evidence](https://github.com/omniviewdev/systems-broker/blob/main/docs/evidence/filesystem-reconciliation-native.json) covers thirteen Darwin and eleven non-root Linux scenarios, with 256/512-name Darwin profiles through real framed transport. CPU/heap samples include fixture and harness overhead. Linux filesystem races also passed without network or capabilities. These are not native Windows, SSH-specific reconciliation, atomic-snapshot, persistent-absence, content-freshness or throughput guarantees. Private raw images, commands, prior failures and profiles remain separate from README assets.

Final [standalone build evidence](evidence/filesystem-reconciliation-build.json) records the published Broker pin, scoped race checks, zero-issue golden lint, clean formatter/protobuf gates and release artifact build. Native terminal captures exercised the same reconciliation behavior before the final concurrent-close claim hardening; deterministic native-close race tests cover that final change.

## Filesystem visual hierarchy

The directory replaces its Type column with compact entry glyphs and retains Name/Size columns. Decoration happens only while formatting visible cells; native names, filters, natural ordering, selection keys and Live change markers retain their existing ownership.

Root, selection and expanded inspectors use aligned description-list fields: muted labels, distinct values and warning-colored stale/error evidence. Technical identity and coverage sections remain opt-in. Preview rendering and page-scroll steps share one responsive height budget; remote values are escaped before trusted local styles.

[Native visual evidence](evidence/filesystem-hierarchy-ui.json) records sixteen actual Files captures at 120×40 and 80×24: roots, glyph listing, file selection, previews, expanded evidence, Live/stale content and help/Escape. Files and app race checks passed; whole-module golden lint reported zero issues and formatter diff was clean. The standalone Console build uses the published immutable Broker module without a workspace or replacement. Initial invalid test evidence, test-complexity failures and terminal setup corrections remain recorded; no SDK validation or lint rule was weakened.

## Shared process and service inspector checkpoint

[Stage-one evidence](evidence/rich-inspectors-stage1.json) records the shared terminal-safe description renderer, aligned process/service facts, preserved resource cards and honest native state. Scoped race checks, zero-issue golden lint, clean formatting and a standalone immutable-SDK build passed. Actual launchd inspection/navigation ran at both terminal sizes; the wide process capture selected an owned CPU/memory workload. Compact process defaults remain a full-width list. Package management and broader observation-panel diagnostics are separate ongoing work, not claimed by this checkpoint.

## Rich observation panels and package browsing integration

[Native observation evidence](evidence/rich-panels-native.json) adds actual CPU/memory bars and sampled histories, compact network/identity/capability/diagnostic facts, selected service facts and columned modal help at 120×40 and 80×24. Recorder PTYs now exactly match application PTYs, avoiding unused tmux fill around captures. Unknown coverage and native limitations remain visible; diagnostic transport tails require explicit `d`.

[Initial package browsing evidence](evidence/package-browsing-stage1.json) records real installed evidence and explicitly refreshed official formula/cask catalogues through the actual local application. Native visual review rejected its policy/hash-heavy inspector. The [accepted scan-first checkpoint](evidence/package-cards-native.json) replaces that hierarchy with compact facts, word-wrapped values and explicit `d` technical evidence. Fourteen fresh native captures pass at both terminal sizes; scoped races, whole-module zero-issue golden lint and a standalone immutable-SDK build pass without a workspace or replacement. Those browsing scenarios did not start an owner or grant package execution. Their recorded native-management limitations are historical; the separate owned-fixture result follows.

## Native package management: owned fixture acceptance

[Native package evidence](evidence/package-managed-native.json) binds actual captures and retained receipts to Console `f68526b`, immutable SDK/Broker `bf5ed8db0ace`, and the source-bound native binaries. Execution used a genuine Homebrew installation in one owned isolated macOS arm64 prefix, with explicit fixture-only `darwin-admin-git-v1` trust policy. The production default remains `strict-v1`; no production-prefix compatibility or broader trust approval is inferred.

The five package views are Installed, Available, Updates, Jobs, and Providers. Earlier browsing evidence covers command-free inventory and explicit official catalogue refresh; search and paging stay cache-only. These managed scenarios add exact enrolled-provider discovery, explicit native query, complete effect review, actual typed approval, and retained Jobs evidence. Console uses the shared typed SDK and transient Broker; an operator started the owner separately. Neither Console startup nor opening a package tab installed or auto-started it.

### Actual terminal review and submission

- **120 × 40:** actual native provider/update facts and all three review pages; the read-only review reached **83/83 lines**.
- **80 × 24:** actual compact facts and all seven review pages; the read-only review reached **103/103 lines**.
- Both read-only sessions closed review without authorization. All eight effect boundaries were presented: code, network, cache, dependencies, scripts, cleanup, elevation, and external races.
- A separate **120 × 40** actual Console session requested fresh evidence, completed full review, opened approval, typed the exact displayed phrase, and submitted once. It visibly displayed **APPLYING** before the final receipt. No direct SDK/`brew` substitute, native retry, or automatic apply produced this Console result.

### Observed Console result

| Evidence | Observed value |
| --- | --- |
| Requested native candidate | **3.0.0** for the owned fixture formula |
| Phase / submission | `COMPLETED` / `SUBMITTED` |
| Native result | Started, exited, `SUCCEEDED`, exit **0** |
| Independent requested-target verification | `VERIFIED`; expected **3.0.0** |
| Complete installed versions before | **1.0.0, 2.0.0** |
| Complete installed versions after | **1.0.0, 2.0.0, 3.0.0** |
| Output | stdout **322 B**, stderr **522 B**, retained **843 B**, discarded **1 B** |
| Drainage / loss | Complete **true**; truncated **true** |
| Active barrier | **false** for this completed job |
| Continuing effects | **unknown: true** |

Older kegs remained installed; “2 to 3” names the linked baseline and requested candidate, not exclusive installed-version lists. The Console's compact facts show one version plus a count; technical evidence retains every native before/after version. Exit 0 and drainage completion do not recover the discarded byte, prove application health, or establish cessation of independent script effects. No cleanup or rollback was requested.

### Separate SDK continuity proof

The preceding real SDK fixture operation requested **2.0.0**, retained **1.0.0 and 2.0.0**, and completed after its initiating client closed and the owner listener stopped/restarted. Recorded native processes show the same typed worker and Homebrew child while the listener was absent. Read-only lookup through the restarted listener returned native exit **0**, complete drainage, and requested-target `VERIFIED`. A duplicate original submission returned the existing job; a mismatched intent digest was rejected. This is ownership/idempotency evidence, not a second Console UI run.

That SDK receipt independently reported **2 B discarded**, truncation **true**, and continuing effects **unknown: true**. Its cleared barrier does not imply lossless diagnostics or containment of every native script effect.

### Preserved uncertainty and public demonstration limits

The earlier, separate `native-lab` admission remains **`INDETERMINATE` / `MAY_HAVE_SUBMITTED`**, with unknown native/verification outcomes and its active barrier retained. The successful isolated-prefix work did **not** clear, retry, delete, modify, or settle that case. Missing start evidence is not safe replay authority.

The public [package update GIF](assets/package-updates.gif) contains only three cropped actual 120 × 40 PNG captures: Updates, APPLYING, and the verified result. All decoded frames received visual review; full FFmpeg decoding passed. The same **782 × 369** left-data-area crop removes private scope paths and job identifiers. Full review, exact phrases, tokens, and approval screens remain private. Its **11 seconds** are editorial frame holds, not native elapsed time or a benchmark; required review and exact typed approval are omitted from the demonstration.

These results establish one owned macOS arm64 Homebrew formula workflow. They do not establish native Linux package execution, cask execution, dpkg/APK transactions, another manager, production-prefix support, a performance guarantee, or universal cessation of native effects.
