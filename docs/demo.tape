# Record the actual console against one disposable, non-root native Ubuntu SSH VM.
# Run through scripts/capture-demo.sh; inspect this tape before executing it.
# Required environment: SYSTEMS_CONSOLE_DEMO_CONFIG and SYSTEMS_CONSOLE_DEMO_BINARY.
# The runner checks private paths, loopback-only SSH, explicit keys and pinned trust.
# No build, credential prompt, remote shell command, or service mutation occurs here.
# Native fixtures: /home/console/demo, console-demo.service, and 663 dpkg packages.
# Readable 1152x800 frame; install JetBrains Mono for reproducible font metrics.
# Sleeps are reading time. Bounded waits require real visible application states.
# Keep VHS's real text transcript inside the ignored private recording directory.
Output .test/demo/terminal.txt
Output .test/demo/demo.gif
Require bash
Set Shell bash
Set Width 1152
Set Height 800
Set FontFamily "JetBrains Mono"
Set FontSize 16
Set LetterSpacing 1
Set LineHeight 1.15
Set Padding 16
Set WindowBar Colorful
Set BorderRadius 8
Set Framerate 10
Set TypingSpeed 65ms
Set CursorBlink false
Set Theme { "background": "#0b1220", "foreground": "#dbe6f0", "black": "#172133", "red": "#ef7d88", "green": "#88c9a1", "yellow": "#e5c27c", "blue": "#8aaef0", "magenta": "#bca1e8", "cyan": "#7bced7", "white": "#dbe6f0", "brightBlack": "#64748b", "brightRed": "#ff9ca5", "brightGreen": "#a4e2ba", "brightYellow": "#f5d99b", "brightBlue": "#acc8ff", "brightMagenta": "#d5bcff", "brightCyan": "#a2e8ee", "brightWhite": "#f5f8fc", "selection": "#263c58", "cursor": "#a2e8ee" }
# Opt into the application's real color theme rather than an inherited NO_COLOR.
Env NO_COLOR ""
Env TERM "xterm-256color"
Env COLORTERM "truecolor"

# Hide only the launch command. Environment variable names, not values, are typed.
Hide
Type `"$SYSTEMS_CONSOLE_DEMO_BINARY" --config "$SYSTEMS_CONSOLE_DEMO_CONFIG" --connect "$SYSTEMS_CONSOLE_DEMO_PROFILE" --no-mouse`
Enter
Wait+Screen@15s /SYSTEMS CONSOLE/
Show
Wait+Screen@15s /Committed (SYNCHRONIZED|PARTIAL)/
Sleep 5s
Screenshot .test/demo/01-overview.png
Sleep 150ms

# The unfiltered committed process forest, not a handpicked mock process list.
Type "2"
Wait+Screen@10s /SYNCHRONIZED watch|PARTIAL native visibility/
Sleep 5s
Screenshot .test/demo/02-process-forest.png
Sleep 150ms
PageDown
Sleep 2s

# Explicit root discovery, native-order browse, and one bounded regular-file read.
Type "3"
Wait+Screen@10s /Content grant: true/
Sleep 2s
Screenshot .test/demo/03-filesystem-roots.png
Sleep 150ms
Enter
Wait+Screen@10s /iterator EOF; not a snapshot/
Sleep 2s
Type "/README.txt"
Enter
Enter
Wait+Screen@10s /Preview text.*offset 0.*EOF true/
Sleep 4s
Screenshot .test/demo/04-file-preview.png
Sleep 150ms
Type "x"
Wait+Screen@5s /Preview hex/
Sleep 2s

# Observe real systemd state. This recording requests no restart or other action.
Type "4"
Wait+Screen@10s /linux:systemd-system-bus/
Type "/console-demo.service"
Enter
Wait+Screen@5s /console-demo.service/
Sleep 2s
Enter
Wait+Screen@10s /Fresh inspection: loaded.*active.*running/
Sleep 4s
Screenshot .test/demo/05-systemd-unit.png
Sleep 150ms
Escape

# Read the installed dpkg database, then inspect a real selected package.
Type "5"
Wait+Screen@15s /663.663 loaded.*installed 663/
Sleep 4s
Screenshot .test/demo/06-package-inventory.png
Sleep 150ms
Type "/dpkg:arm64"
Enter
Enter
Wait+Screen@5s /Name: dpkg/
Sleep 3s
Screenshot .test/demo/07-package-details.png
Sleep 150ms
Escape
Escape

# Capability coverage, discoverable help, and the real view palette.
Type "8"
Wait+Screen@10s /Committed (SYNCHRONIZED|PARTIAL)/
Sleep 3s
Screenshot .test/demo/08-capabilities.png
Sleep 150ms
Type "?"
Wait+Screen@5s /Explore first. Change only with explicit authority./
Sleep 3s
Screenshot .test/demo/09-help.png
Sleep 150ms
Escape
Ctrl+k
Wait+Screen@5s /Jump to a native view/
Type "Overview"
Sleep 3s
Screenshot .test/demo/10-palette.png
Sleep 150ms
Enter
Wait+Screen@10s /Committed (SYNCHRONIZED|PARTIAL)/
Sleep 2s
Ctrl+c
Wait+Line@10s /> ?$/
Sleep 1s
