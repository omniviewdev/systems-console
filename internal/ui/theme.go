package ui

import "charm.land/lipgloss/v2"

// Theme owns semantic styles; pane data never supplies escape sequences or colors.
// Root recreates this value when the terminal background changes.
type Theme struct {
	Text     lipgloss.Style
	Heading  lipgloss.Style
	Accent   lipgloss.Style
	Dim      lipgloss.Style
	Border   lipgloss.Style
	Selected lipgloss.Style
	Danger   lipgloss.Style
	Success  lipgloss.Style
	Warning  lipgloss.Style
}

// NewTheme builds dark/light styles without mutable package globals.
// Any nonempty NO_COLOR value should make the caller select noColor.
func NewTheme(dark, noColor bool) *Theme {
	theme := &Theme{}
	if noColor {
		return theme
	}
	foreground, muted, accent := "#243447", "#65758b", "#146b8f"
	selection, danger, success, warning := "#dceef4", "#aa2b3a", "#267149", "#8c620e"
	if dark {
		foreground, muted, accent = "#dce7f3", "#8c9fb7", "#70d6d1"
		selection, danger, success, warning = "#1d3348", "#ff8594", "#8bdbad", "#edc779"
	}
	theme.Text = lipgloss.NewStyle().Foreground(lipgloss.Color(foreground))
	theme.Heading = lipgloss.NewStyle().Foreground(lipgloss.Color(foreground)).Bold(true)
	theme.Accent = lipgloss.NewStyle().Foreground(lipgloss.Color(accent))
	theme.Dim = lipgloss.NewStyle().Foreground(lipgloss.Color(muted))
	theme.Border = lipgloss.NewStyle().Foreground(lipgloss.Color(muted))
	theme.Selected = lipgloss.NewStyle().
		Foreground(lipgloss.Color(foreground)).
		Background(lipgloss.Color(selection)).
		Bold(true)
	theme.Danger = lipgloss.NewStyle().Foreground(lipgloss.Color(danger))
	theme.Success = lipgloss.NewStyle().Foreground(lipgloss.Color(success))
	theme.Warning = lipgloss.NewStyle().Foreground(lipgloss.Color(warning))
	return theme
}
