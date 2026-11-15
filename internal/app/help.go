package app

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	helpPreferredWidth      = 104
	helpColumnMinimum       = 88
	helpColumnGap           = 4
	helpLocalColumnParts    = 3
	helpTotalColumnParts    = 5
	helpStackedWidth        = 28
	helpKeyMinimumWidth     = 8
	helpKeyWidthDivisor     = 3
	helpBindingGap          = "  "
	helpBindingGapWidth     = len(helpBindingGap)
	helpCardChrome          = 3
	helpCardHorizontalInset = 4
	helpCardMinimumWidth    = 8
	helpCardMinimumHeight   = 4
	helpCardCompactHeight   = 2
	helpOuterColumns        = 4
	helpOuterRows           = 2
	helpMarginMinimumWidth  = 12
	helpMarginMinimumHeight = 8
	helpCenterDivisor       = 2
	helpWheelRows           = 3
	helpGlobalGroup         = "Global"
)

type helpSize struct {
	width, height int
}

type helpLayout struct {
	lines                          []string
	width, height, visible, offset int
}

func (model *Model) helpKey(key string) tea.Cmd {
	switch key {
	case keyEscape, "?":
		model.screen = model.connectedScreen()
	case "up", "k", "ctrl+p":
		model.scrollHelp(-1)
	case keyDown, "j", "ctrl+n":
		model.scrollHelp(1)
	case "pgup", "ctrl+u":
		area := model.helpArea()
		layout := model.layoutHelp(area.width, area.height)
		model.helpOffset = max(0, layout.offset-max(1, layout.visible))
	case "pgdown", "ctrl+d":
		area := model.helpArea()
		layout := model.layoutHelp(area.width, area.height)
		model.helpOffset = min(max(0, len(layout.lines)-layout.visible), layout.offset+max(1, layout.visible))
	case "home", "g":
		model.helpOffset = 0
	case "end", "G":
		area := model.helpArea()
		layout := model.layoutHelp(area.width, area.height)
		model.helpOffset = max(0, len(layout.lines)-layout.visible)
	}
	return nil
}

func (model *Model) helpArea() helpSize {
	if model.width < minWidth || model.height < minHeight {
		return helpSize{width: model.width, height: model.height}
	}
	return helpSize{width: model.width - frameColumns, height: model.height - frameLines}
}

func (model *Model) scrollHelp(delta int) {
	area := model.helpArea()
	layout := model.layoutHelp(area.width, area.height)
	model.helpOffset = min(max(0, layout.offset+delta), max(0, len(layout.lines)-layout.visible))
}

func (model *Model) helpView() string {
	area := model.helpArea()
	return model.renderHelp(model.bodyFor(model.overlayOrigin), area.width, area.height)
}

func (model *Model) layoutHelp(width, height int) helpLayout {
	if width <= 0 || height <= 0 {
		return helpLayout{}
	}
	if width >= helpMarginMinimumWidth {
		width -= helpOuterColumns
	}
	if height >= helpMarginMinimumHeight {
		height -= helpOuterRows
	}
	layout := helpLayout{width: min(helpPreferredWidth, width), height: height}
	if layout.width < helpCardMinimumWidth || layout.height < helpCardMinimumHeight {
		layout.height = min(layout.height, helpCardCompactHeight)
		return layout
	}
	layout.lines = model.helpLines(layout.width - helpCardHorizontalInset)
	layout.height = min(layout.height, len(layout.lines)+helpCardChrome)
	layout.visible = layout.height - helpCardChrome
	layout.offset = min(max(0, model.helpOffset), max(0, len(layout.lines)-layout.visible))
	return layout
}

func (model *Model) helpLines(width int) []string {
	var local []pane.HelpBinding
	if model.overlayOrigin == screenPane {
		if helper, ok := model.panes[model.active].(interface{ Help() []pane.HelpBinding }); ok {
			local = helper.Help()
		}
	}
	global := []pane.HelpBinding{
		{Keys: "1–9", Action: "Switch view", Group: helpGlobalGroup},
		{Keys: "Ctrl+H", Action: "Servers", Group: helpGlobalGroup},
		{Keys: "Ctrl+K", Action: "Command palette", Group: helpGlobalGroup},
		{Keys: "?", Action: "Open / close help", Group: helpGlobalGroup},
		{Keys: "Ctrl+C", Action: "Quit", Group: helpGlobalGroup},
		{Keys: "q", Action: "Quit outside text or detail input", Group: helpGlobalGroup},
	}
	if width >= helpColumnMinimum && len(local) != 0 {
		leftWidth := width * helpLocalColumnParts / helpTotalColumnParts
		rightWidth := width - leftWidth - helpColumnGap
		left := model.helpBindingLines(local, leftWidth)
		right := model.helpBindingLines(global, rightWidth)
		lines := make([]string, max(len(left), len(right)))
		for index := range lines {
			var first, second string
			if index < len(left) {
				first = left[index]
			}
			if index < len(right) {
				second = right[index]
			}
			lines[index] = helpPad(first, leftWidth) + strings.Repeat(" ", helpColumnGap) + second
		}
		return lines
	}
	lines := model.helpBindingLines(local, width)
	if len(lines) != 0 {
		lines = append(lines, "")
	}
	return append(lines, model.helpBindingLines(global, width)...)
}

func (model *Model) helpBindingLines(bindings []pane.HelpBinding, width int) []string {
	keyWidth := 0
	for _, binding := range bindings {
		keyWidth = max(keyWidth, ansi.StringWidth(ui.Safe(binding.Keys)))
	}
	keyWidth = min(keyWidth, max(helpKeyMinimumWidth, width/helpKeyWidthDivisor))
	var lines []string
	lastGroup := ""
	for _, binding := range bindings {
		group := ui.Safe(binding.Group)
		if group == "" {
			group = model.active.String()
		}
		if group != lastGroup {
			if len(lines) != 0 {
				lines = append(lines, "")
			}
			for line := range strings.SplitSeq(ansi.Wrap(group, width, ""), "\n") {
				lines = append(lines, model.theme.Accent.Bold(true).Render(line))
			}
			lastGroup = group
		}
		lines = model.appendHelpBinding(lines, binding, width, keyWidth)
	}
	return lines
}

func (model *Model) appendHelpBinding(lines []string, binding pane.HelpBinding, width, keyWidth int) []string {
	if width < helpStackedWidth {
		for line := range strings.SplitSeq(ansi.Wrap(ui.Safe(binding.Keys), width, ""), "\n") {
			lines = append(lines, model.theme.Accent.Render(line))
		}
		actionWidth := max(1, width-helpBindingGapWidth)
		for line := range strings.SplitSeq(ansi.Wrap(ui.Safe(binding.Action), actionWidth, ""), "\n") {
			lines = append(lines, helpBindingGap+line)
		}
		return lines
	}
	keys := strings.Split(ansi.Wrap(ui.Safe(binding.Keys), keyWidth, ""), "\n")
	actions := strings.Split(ansi.Wrap(ui.Safe(binding.Action), width-keyWidth-helpBindingGapWidth, ""), "\n")
	for index := range max(len(keys), len(actions)) {
		key, action := "", ""
		if index < len(keys) {
			key = model.theme.Accent.Render(keys[index])
		}
		if index < len(actions) {
			action = actions[index]
		}
		lines = append(lines, helpPad(key, keyWidth)+helpBindingGap+action)
	}
	return lines
}

func (model *Model) helpCard(layout helpLayout) string {
	if layout.width == 0 || layout.height == 0 {
		return ""
	}
	if layout.width < helpCardMinimumWidth || layout.height < helpCardMinimumHeight {
		lines := make([]string, layout.height)
		if len(lines) > 1 {
			lines[0] = model.theme.Accent.Render(ui.Clip("Help", layout.width))
		}
		lines[len(lines)-1] = ansi.Cut("Esc/? Close", 0, layout.width)
		return strings.Join(lines, "\n")
	}
	lines := make([]string, 0, layout.visible+1)
	for index := range layout.visible {
		line := ""
		if position := layout.offset + index; position < len(layout.lines) {
			line = layout.lines[position]
		}
		lines = append(lines, " "+line)
	}
	lines = append(lines, " "+model.theme.Dim.Render(helpFooter(layout.width-helpCardHorizontalInset, layout)))
	title := "Keyboard"
	if model.overlayOrigin == screenPane {
		title += " · " + model.active.String()
	}
	return ui.Frame(model.theme, title, strings.Join(lines, "\n"), layout.width, layout.height)
}

func helpFooter(width int, layout helpLayout) string {
	if len(layout.lines) <= layout.visible {
		return ansi.Cut("Esc / ? Close", 0, width)
	}
	position := strconv.Itoa(
		layout.offset+1,
	) + "–" + strconv.Itoa(
		min(len(layout.lines), layout.offset+layout.visible),
	) +
		"/" + strconv.Itoa(
		len(layout.lines),
	)
	for _, footer := range []string{
		"Esc / ? Close · ↑↓ Scroll · PgUp/PgDn Page  " + position,
		"Esc / ? Close · ↑↓ Scroll  " + position,
		"Esc / ? Close · ↑↓ Scroll",
		"Esc/? Close · ↑↓ Scroll",
		"Esc/? Close · ↑↓",
		"Esc / ? Close",
		"Esc/?",
	} {
		if ansi.StringWidth(footer) <= width {
			return footer
		}
	}
	return ansi.Cut("Esc/?", 0, width)
}

// renderHelp replaces only the centered card cells, preserving the live view around it.
func (model *Model) renderHelp(background string, width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	layout := model.layoutHelp(width, height)
	card := strings.Split(model.helpCard(layout), "\n")
	left, top := (width-layout.width)/helpCenterDivisor, (height-layout.height)/helpCenterDivisor
	var out strings.Builder
	for index := range height {
		line, rest, _ := strings.Cut(background, "\n")
		background = rest
		if index != 0 {
			out.WriteByte('\n')
		}
		if index < top || index >= top+layout.height {
			out.WriteString(helpPad(line, width))
			continue
		}
		out.WriteString(helpPad(ansi.Cut(line, 0, left), left))
		out.WriteString(helpPad(card[index-top], layout.width))
		out.WriteString(helpPad(ansi.Cut(line, left+layout.width, width), width-left-layout.width))
	}
	return out.String()
}

func helpPad(value string, width int) string {
	value = ansi.Cut(value, 0, width)
	return value + strings.Repeat(" ", max(0, width-ansi.StringWidth(value)))
}
