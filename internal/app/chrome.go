package app

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	chromeGap            = 2
	chromeIndicatorWidth = 2
	dialogBorderSize     = 2
	noticeDialogWidth    = 48
)

func (model *Model) titleBar(width int) string {
	brand := model.theme.Accent.Bold(true).Render("◈ SYSTEMS")
	target := strconv.Itoa(len(model.hosts)) + " servers"
	indicator := model.theme.Dim.Render("○")
	if model.connection != nil {
		target = model.connection.Server().Name
		indicator = model.theme.Success.Render("●")
	}
	right := indicator + " " + model.theme.Heading.Render(
		ui.Clip(ui.Safe(target), max(0, width-ansi.StringWidth(brand)-chromeGap-chromeIndicatorWidth)),
	)
	return chromeLine(brand, right, width)
}

func (model *Model) footer(width int) string {
	left := ""
	switch {
	case model.err != "":
		left = model.theme.Danger.Render(ui.Safe(model.err))
	case model.quitting:
		left = model.theme.Dim.Render("Closing…")
	case model.connecting:
		left = model.theme.Accent.Render("Connecting…")
	case model.saving:
		left = model.theme.Accent.Render("Saving…")
	}
	return chromeLine(left, model.theme.Dim.Render("? Help"), width)
}

// maxErrorLines bounds how much of the screen one error may take.
const maxErrorLines = 4

// errorLines wraps an error that does not fit the footer line; a short error returns nil.
// The last line leaves room for the Help hint.
func (model *Model) errorLines(width int) []string {
	if model.err == "" || width <= 0 {
		return nil
	}
	hint := ansi.StringWidth("? Help") + chromeGap
	text := ui.Safe(model.err)
	if ansi.StringWidth(text) <= width-hint {
		return nil
	}
	lines := strings.Split(ansi.Wrap(text, width, ""), "\n")
	if len(lines) > maxErrorLines {
		lines = append(lines[:maxErrorLines-1], ui.Clip(strings.Join(lines[maxErrorLines-1:], " "), width-hint))
	}
	if ansi.StringWidth(lines[len(lines)-1]) > width-hint {
		lines = append(lines, "")
	}
	return lines
}

func chromeLine(left, right string, width int) string {
	right = ui.Clip(right, width)
	left = ui.Clip(left, max(0, width-ansi.StringWidth(right)-chromeGap))
	return left + strings.Repeat(" ", max(0, width-ansi.StringWidth(left)-ansi.StringWidth(right))) + right
}

func navigationLabels(width int) [pane.Count]string {
	labels := [...]string{"Host", "Proc", "Files", "Units", "Pkgs", "Net", "IDs", "Caps", "Diag"}
	compact := [...]string{"H", "P", "F", "U", "K", "N", "I", "C", "D"}
	const fullNavigationWidth = 72
	for index, label := range labels {
		if width < fullNavigationWidth {
			label = compact[index]
		}
		labels[index] = " " + strconv.Itoa(index+1) + " " + label + " "
	}
	return labels
}

func tabAt(column, width int) (pane.ID, bool) {
	if column < 0 || column >= width {
		return 0, false
	}
	start := 0
	for destination, label := range navigationLabels(width) {
		end := start + ansi.StringWidth(label)
		if column < end {
			return pane.ID(destination), true
		}
		start = end
	}
	return 0, false
}

func (model *Model) dialog(title, content string, preferredWidth int) string {
	width, height := model.width-frameColumns, model.height-frameLines
	cardWidth := min(width, preferredWidth)
	cardHeight := min(height, strings.Count(content, "\n")+1+dialogBorderSize)
	card := ui.Frame(model.theme, title, content, cardWidth, cardHeight)
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, card)
}

func (model *Model) resizeInput() {
	width := max(1, model.width-inputSidePadding)
	if model.screen == screenPalette {
		width = min(width, paletteInputWidth)
	}
	model.input.SetWidth(width)
}
