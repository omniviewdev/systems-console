package ui

import (
	"math"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

const (
	frameMaximumWidth  = 512
	frameMaximumHeight = 200
	frameBorderSize    = 2
	gaugeWarningRatio  = 0.9
)

// Frame renders a titled panel within an exact, bounded terminal allocation.
// Content may contain local styles; remote values must already be escaped.
func Frame(theme *Theme, title, content string, width, height int) string {
	width = min(max(width, 0), frameMaximumWidth)
	height = min(max(height, 0), frameMaximumHeight)
	if width == 0 || height == 0 {
		return ""
	}
	if width < frameBorderSize || height < frameBorderSize {
		line := strings.Repeat(" ", width)
		return line + strings.Repeat("\n"+line, height-1)
	}
	inner := width - frameBorderSize
	label := Clip(" "+Safe(title)+" ", inner)
	var out strings.Builder
	out.Grow(width * height)
	out.WriteString(theme.Border.Render("╭"))
	out.WriteString(theme.Accent.Render(label))
	out.WriteString(theme.Border.Render(strings.Repeat("─", max(0, inner-ansi.StringWidth(label))) + "╮"))
	for range height - frameBorderSize {
		line, rest, _ := strings.Cut(content, "\n")
		content = rest
		line = Clip(line, inner)
		out.WriteByte('\n')
		out.WriteString(theme.Border.Render("│"))
		out.WriteString(line)
		out.WriteString(strings.Repeat(" ", max(0, inner-ansi.StringWidth(line))))
		out.WriteString(theme.Border.Render("│"))
	}
	out.WriteByte('\n')
	out.WriteString(theme.Border.Render("╰" + strings.Repeat("─", inner) + "╯"))
	return out.String()
}

// Gauge renders a bounded ratio bar. A negative or nonfinite value is unknown.
func Gauge(theme *Theme, fraction float64, width int) string {
	width = min(max(width, 0), frameMaximumWidth)
	if fraction < 0 || math.IsNaN(fraction) || math.IsInf(fraction, 0) {
		return theme.Dim.Render(strings.Repeat("┄", width))
	}
	filled := min(width, int(math.Round(min(fraction, 1)*float64(width))))
	style := theme.Accent
	if fraction >= gaugeWarningRatio {
		style = theme.Warning
	}
	return style.Render(strings.Repeat("━", filled)) + theme.Border.Render(strings.Repeat("─", width-filled))
}
