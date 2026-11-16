# Record the actual console against one disposable, non-root native Ubuntu SSH VM.
# Run --proof, review both sizes, then --record and --promote with scripts/capture-demo.sh.
# Required environment: SYSTEMS_CONSOLE_DEMO_CONFIG and SYSTEMS_CONSOLE_DEMO_BINARY.
# The runner checks private paths, loopback-only SSH, explicit keys and pinned trust.
# No build, credential prompt, remote shell command, or service mutation occurs here.
# Native fixtures: /home/console/demo, console-demo.service, and 663 dpkg packages.
# The runner sets real 120x40 and 80x24 PTYs; install JetBrains Mono for matching metrics.
# Sleeps are reading time. Bounded waits require real visible application states.
# Layout is generated privately by the runner. VHS records only the real application.
Output .test/demo/compact/current/terminal.txt
Output .test/demo/compact/current/capture.gif
Require bash
Source .test/demo/compact/layout.tape

# Hide only the launch command. Environment variable names, not values, are typed.
Hide
Type@0ms `stty rows "$SYSTEMS_CONSOLE_DEMO_ROWS" cols "$SYSTEMS_CONSOLE_DEMO_COLUMNS" && stty size > "$SYSTEMS_CONSOLE_DEMO_SIZE_FILE" && unset NO_COLOR && "$SYSTEMS_CONSOLE_DEMO_BINARY" --config "$SYSTEMS_CONSOLE_DEMO_CONFIG" --connect "$SYSTEMS_CONSOLE_DEMO_PROFILE" --no-mouse`
Enter
Wait+Screen@15s /SYSTEMS/
Show
Wait+Screen@15s /Memory/
Wait+Screen@10s /Logical +[0-9]+/
Wait+Screen@10s /Busy +[0-9]+(\.[0-9]+)?%/
Wait+Screen@10s /CPU · ([3-9]|[1-9][0-9]+) samples/
Wait+Screen@10s /Memory · ([2-9]|[1-9][0-9]+) samples/
Sleep 5s
Screenshot .test/demo/compact/current/01-overview.png
Sleep 150ms

# View: processes
# The unfiltered committed process forest, not a handpicked mock process list.
Type "2"
Wait+Screen@10s /Process tree/
Wait+Screen@10s /LIVE/
Sleep 5s
Screenshot .test/demo/compact/current/02-process-forest.png
Sleep 150ms
PageDown
Sleep 2s

# View: files
# Explicit root discovery, native-order browse, and one bounded regular-file read.
Type "3"
Wait+Screen@10s /Locations/
Wait+Screen@10s /Root 1/
Sleep 2s
Screenshot .test/demo/compact/current/03-filesystem-roots.png
Sleep 150ms
Enter
Wait+Screen@10s /Directory/
Wait+Screen@10s /notes.txt/
Sleep 2s
Screenshot .test/demo/compact/current/04-directory.png
Sleep 150ms
Type "/notes.txt"
Enter
Enter
Wait+Screen@10s /text ·/
Wait+Screen@5s /Native Linux fixture[.]/
Sleep 4s
Screenshot .test/demo/compact/current/05-file-preview.png
Sleep 150ms
Type "x"
Wait+Screen@5s /hex ·/
Sleep 2s
Screenshot .test/demo/compact/current/06-file-hex.png
Sleep 150ms

# View: services
# Observe real systemd state. This recording requests no restart or other action.
Type "4"
Wait+Screen@10s /LIVE/
Type "/console-demo.service"
Enter
Wait+Screen@5s /console-demo.service/
Sleep 2s
Enter
Wait+Screen@10s /State +active . VERIFIED/
Wait+Screen@5s /Native +systemd . loaded/
Wait+Screen@5s /PID +[0-9]+/
Wait+Screen@5s /Substate +running/
Sleep 4s
Screenshot .test/demo/compact/current/07-systemd-unit.png
Sleep 150ms
Escape

# View: packages
# Read the installed dpkg database, then inspect a real selected package.
Type "5"
Wait+Screen@15s /663 packages/
Sleep 4s
Screenshot .test/demo/compact/current/08-package-inventory.png
Sleep 150ms
Type "/dpkg:arm64"
Enter
Enter
Wait+Screen@5s /Recorded metadata/
Wait+Screen@5s /Arch +arm64/
Wait+Screen@5s /State +installed/
Sleep 3s
Screenshot .test/demo/compact/current/09-package-details.png
Sleep 150ms
Escape
Escape

# View: tools
# Capability coverage, discoverable help, and the real view palette.
Type "8"
Wait+Screen@10s /Availability/
Sleep 3s
Screenshot .test/demo/compact/current/10-capabilities.png
Sleep 150ms
Type "?"
Wait+Screen@5s /Keyboard/
Sleep 3s
Screenshot .test/demo/compact/current/11-help.png
Sleep 150ms
Escape
Ctrl+k
Wait+Screen@5s /Command palette/
Type "Overview"
Sleep 3s
Screenshot .test/demo/compact/current/12-palette.png
Sleep 150ms
Enter
Wait+Screen@10s /Memory/
Wait+Screen@10s /Logical +[0-9]+/
Sleep 2s
Ctrl+c
Wait+Line@10s /> ?$/
Sleep 1s
