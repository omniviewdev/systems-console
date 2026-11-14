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
		view.Content = ui.Clip("Resize to 60×18", model.width)
		return view
	}
	width, height := model.width-frameColumns, model.height-frameLines
	var out strings.Builder
	out.Grow(model.width * model.height)
	out.WriteString(" " + model.titleBar(width) + "\n")
	out.WriteString(" " + model.navigation(width) + "\n")
	body := lipgloss.NewStyle().Width(width).Height(height).MaxWidth(width).MaxHeight(height).Render(model.body())
	for line := range strings.SplitSeq(body, "\n") {
		out.WriteString(" " + line + "\n")
	}
	out.WriteString(" " + model.footer(width))
	view.Content = out.String()
	return view
}

func (model *Model) navigation(width int) string {
	var out strings.Builder
	for destination, text := range navigationLabels(width) {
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
		return model.dialog("Disconnected", "Choose a server with Ctrl+H.", noticeDialogWidth)
	case screenHosts:
		return model.hostView()
	case screenForm:
		return model.formView()
	case screenPrompt:
		if model.prompt == nil {
			return model.dialog("Authentication", "Cancelled", noticeDialogWidth)
		}
		return model.dialog(ui.Safe(model.prompt.prompt.Title),
			ui.SafeLines(model.prompt.prompt.Message, authPromptLines)+"\n\n"+model.input.View()+
				"\n\nEnter Continue    Esc Cancel", model.width-frameColumns)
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
	width, height := model.width-frameColumns, model.height-frameLines
	content := model.hostTable.View(model.theme, hostRows(model.hosts))
	if len(model.hosts) == 0 {
		content = lipgloss.Place(
			max(0, width-hostFrameSize),
			max(0, height-hostFrameSize),
			lipgloss.Center,
			lipgloss.Center,
			model.theme.Dim.Render("No servers")+"\n\n"+model.theme.Accent.Render("+ Add server  [a]"),
		)
	}
	return ui.Frame(model.theme, "Servers", content, width, height)
}

func (model *Model) formView() string {
	var out strings.Builder
	visible := max(1, (model.height-frameLines-formIntroLines)/formFieldRows)
	start := max(0, model.field-visible+1)
	end := min(formFieldCount, start+visible)
	for index := start; index < end; index++ {
		label := strconv.Itoa(index+1) + "/" + strconv.Itoa(formFieldCount) + "  " + formLabel(index)
		style := model.theme.Dim
		if index == model.field {
			style = model.theme.Accent
		}
		out.WriteString(style.Render(ui.Clip(label, model.width-formLabelPadding)) + "\n")
		out.WriteString(model.form[index].View() + "\n")
	}
	out.WriteString(model.theme.Dim.Render("Tab Next    Ctrl+S Save    Esc Cancel"))
	return ui.Frame(model.theme, "New server", out.String(), model.width-frameColumns, model.height-frameLines)
}

func (model *Model) trustView() string {
	if model.unknown == nil {
		return model.dialog("SSH trust", "No pending host key", model.width-frameColumns)
	}
	unknown := model.unknown
	text := "Host       " + ui.Safe(unknown.Host) + "\n" +
		"Algorithm  " + ui.Safe(unknown.Algorithm) + "\nFingerprint\n" +
		model.theme.Accent.Render(ui.Safe(unknown.Fingerprint)) + "\n\n" +
		model.theme.Warning.Render("Verify through a separate trusted channel.") + "\n\n"
	switch {
	case model.trusting:
		text += "Saving approved key…\nCtrl+C exits; committed trust may remain."
	case unknown.KnownHostsPath == "":
		text += "Enrollment unavailable\nEsc Cancel"
	default:
		text += ui.Safe(unknown.KnownHostsPath) + "\n\n" +
			model.theme.Heading.Render("[y] Trust exact key    [n / Esc] Reject")
	}
	return model.dialog("Unknown SSH host key", text, model.width-frameColumns)
}

func (model *Model) helpView() string {
	const localHelpHeight = 8
	content := "1–9 Views     Ctrl+H Servers\nCtrl+K Palette     Ctrl+C / q Quit\n\n"
	if helper, ok := model.panes[model.active].(interface{ Help() string }); ok && model.overlayOrigin == screenPane {
		content += ui.SafeLines(helper.Help(), localHelpHeight) + "\n\n"
	}
	content += model.theme.Dim.Render("Esc to close")
	return ui.Frame(model.theme, "Keyboard", content, model.width-frameColumns, model.height-frameLines)
}

func (model *Model) paletteView() string {
	var out strings.Builder
	out.WriteString(model.input.View() + "\n\n")
	for index, destination := range model.paletteIDs() {
		text := "  " + destination.String()
		if index == model.paletteIndex {
			text = model.theme.Selected.Render(text)
		}
		out.WriteString(text + "\n")
	}
	return model.dialog("Command palette", out.String(), paletteWidth)
}
