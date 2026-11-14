package app

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

// View renders only bounded terminal cells; each pane formats visible data itself.
func (model *Model) View() tea.View {
	view := tea.NewView("")
	view.AltScreen = true
	if model.settings.Mouse {
		view.MouseMode = tea.MouseModeCellMotion
	}
	if model.width < minWidth || model.height < minHeight {
		view.Content = ui.Clip("Systems Console needs 60×18 cells. Enlarge terminal; Ctrl+C quits.", model.width)
		return view
	}
	width, height := model.width-frameColumns, model.height-frameLines
	var out strings.Builder
	out.Grow(model.width * model.height)
	target := "Select a target"
	if model.connection != nil {
		target = model.connection.Server().Name
	}
	out.WriteString(
		"  " + model.theme.Accent.Bold(true).
			Render("◈ SYSTEMS CONSOLE") +
			"  " + model.theme.Dim.Render(
			ui.Clip(ui.Safe(target), width-titlePrefixWidth),
		) + "\n",
	)
	out.WriteString("  " + model.theme.Dim.Render(ui.Clip(model.authority(), width)) + "\n")
	out.WriteString("  " + model.navigation(width) + "\n")
	out.WriteString("  " + model.theme.Border.Render(strings.Repeat("─", width)) + "\n")
	body := model.body()
	body = lipgloss.NewStyle().Width(width).Height(height).MaxWidth(width).MaxHeight(height).Render(body)
	for line := range strings.SplitSeq(body, "\n") {
		out.WriteString("  " + line + "\n")
	}
	status := model.status
	style := model.theme.Dim
	if model.err != "" {
		status, style = "Error: "+model.err, model.theme.Danger
	}
	out.WriteString("  " + style.Render(ui.Clip(ui.Safe(status), width)) + "\n")
	out.WriteString(
		"  " + model.theme.Dim.Render(
			ui.Clip("1–9 views · Ctrl+H hosts · Ctrl+K palette · ? help · Ctrl+C quit", width),
		),
	)
	view.Content = out.String()
	return view
}

func (model *Model) authority() string {
	if model.connection == nil {
		return "Native SSH · read-only by default · authority is explicit, never inherited"
	}
	server := model.connection.Server()
	read := false
	for index := range server.FilesystemRoots {
		read = read || server.FilesystemRoots[index].ReadContent
	}
	return "Roots " + strconv.Itoa(len(server.FilesystemRoots)) + " · file contents " + onOff(read) +
		" · process actions " + onOff(server.ProcessControl) + " · service grants " + strconv.Itoa(len(server.ServiceGrants))
}

func onOff(value bool) string {
	if value {
		return "on"
	}
	return "off"
}

func (model *Model) navigation(width int) string {
	labels := [...]string{"Host", "Proc", "Files", "Units", "Pkgs", "Net", "IDs", "Caps", "Diag"}
	var out strings.Builder
	for destination, label := range labels {
		if destination != 0 {
			out.WriteString(" ")
		}
		text := strconv.Itoa(destination+1) + " " + label
		if pane.ID(destination) == model.active && model.screen == screenPane {
			out.WriteString(model.theme.Selected.Render(text))
		} else {
			out.WriteString(model.theme.Dim.Render(text))
		}
	}
	return ui.Clip(out.String(), width)
}

func (model *Model) body() string {
	switch model.screen {
	case screenPane:
		if model.connection != nil {
			return model.panes[model.active].View().Content
		}
		return "No active connection. Ctrl+H opens targets."
	case screenHosts:
		return model.hostView()
	case screenForm:
		return model.formView()
	case screenPrompt:
		if model.prompt == nil {
			return "Authentication cancelled"
		}
		return model.theme.Heading.Render(ui.Safe(model.prompt.prompt.Title)) + "\n\n" +
			ui.SafeLines(model.prompt.prompt.Message, authPromptLines) + "\n\n" + model.input.View() +
			"\n\nEnter submits · Esc cancels · secrets never enter profiles or history"
	case screenTrust:
		return model.trustView()
	case screenHelp:
		return model.helpView()
	case screenPalette:
		return model.paletteView()
	}
	return ""
}

func (model *Model) hostView() string {
	intro := model.theme.Heading.Render(
		"Your servers",
	) + "  " + model.theme.Dim.Render(
		"Enter connect · a add target · r rescan SSH config",
	)
	if len(model.hosts) == 0 {
		return intro + "\n\nNo saved targets or literal SSH aliases found.\n\nPress a to define an SSH or local target.\nSSH discovery reads configuration only; it never runs commands or probes hosts.\n\nBroker artifacts must come from your trusted local bundle."
	}
	return intro + "\n\n" + model.hostTable.View(model.theme, hostRows(model.hosts))
}

func (model *Model) formView() string {
	var out strings.Builder
	out.WriteString(model.theme.Heading.Render("Add a target") + "\n")
	out.WriteString("Tab / Shift+Tab fields · Ctrl+S save · Esc cancel\n\n")
	visible := max(1, (model.height-frameLines-formIntroLines)/formFieldRows)
	start := max(0, model.field-visible+1)
	end := min(formFieldCount, start+visible)
	for index := start; index < end; index++ {
		label := strconv.Itoa(index+1) + "/" + strconv.Itoa(formFieldCount) + "  " + formLabel(index)
		out.WriteString(model.theme.Dim.Render(ui.Clip(label, model.width-formLabelPadding)) + "\n")
		out.WriteString(model.form[index].View() + "\n\n")
	}
	out.WriteString(model.theme.Warning.Render("Native permissions still apply. Grants never elevate privileges."))
	return out.String()
}

func (model *Model) trustView() string {
	if model.unknown == nil {
		return "No pending host key decision"
	}
	unknown := model.unknown
	text := model.theme.Warning.Render("Unknown SSH host key") + "\n\n" +
		"Host         " + ui.Safe(unknown.Host) + "\n" +
		"Algorithm    " + ui.Safe(unknown.Algorithm) + "\n" +
		"Fingerprint  " + ui.Safe(unknown.Fingerprint) + "\n\n" +
		"Verify this fingerprint through a separate trusted channel.\nChanged or revoked keys cannot be accepted here.\n\n"
	if model.trusting {
		return text + "Approval committed. Saving this exact key; wait for the result.\nCtrl+C exits; an already committed trust entry may remain."
	}
	if unknown.KnownHostsPath == "" {
		return text + "No permitted enrollment file. Configure trust explicitly.\nEsc returns without trusting this host."
	}
	return text + "Store in " + ui.Safe(unknown.KnownHostsPath) + "\n\n" +
		model.theme.Heading.Render("y trust this exact key and reconnect · n / Esc reject")
}

func (model *Model) helpView() string {
	return model.theme.Heading.Render("Explore first. Change only with explicit authority.") + "\n\n" +
		"1–9           Switch native views; only active view streams\n" +
		"Ctrl+H        Targets from SSH config and saved profiles\n" +
		"Ctrl+K        Search view palette\n" +
		"↑ ↓ / j k     Move selection · Enter inspect\n" +
		"/             Search loaded facts where supported\n" +
		"Esc           Leave input, details, or confirmation\n" +
		"Ctrl+C / q    Close streams and owned broker, then quit\n\n" +
		"Each view shows its own navigation and action keys.\n" +
		"Filesystem roots, content reads, process actions, and unit actions\nare separate grants. Unsupported and partial data stay visible.\n\n" +
		"Press any key to return."
}

func (model *Model) paletteView() string {
	var out strings.Builder
	out.WriteString(model.theme.Heading.Render("Jump to a native view") + "\n\n" + model.input.View() + "\n\n")
	for index, destination := range model.paletteIDs() {
		text := "  " + destination.String()
		if index == model.paletteIndex {
			text = model.theme.Selected.Render(text)
		}
		out.WriteString(text + "\n")
	}
	out.WriteString("\n↑ ↓ choose · Enter open · Esc cancel")
	return out.String()
}
