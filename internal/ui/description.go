package ui

import "github.com/charmbracelet/x/ansi"

const (
	descriptionLabelWidth = 10
	descriptionPadding    = "            "
)

// Description renders an aligned label and value after escaping remote text.
// The caller clips the locally styled result to its allocated terminal width.
func Description(theme *Theme, label, value string) string {
	return descriptionLabel(theme, label) + theme.Text.Render(Safe(value))
}

// DescriptionWarning preserves field alignment while highlighting uncertainty.
func DescriptionWarning(theme *Theme, label, value string) string {
	return descriptionLabel(theme, label) + theme.Warning.Render(Safe(value))
}

// DescriptionDanger preserves field alignment while highlighting an error.
func DescriptionDanger(theme *Theme, label, value string) string {
	return descriptionLabel(theme, label) + theme.Danger.Render(Safe(value))
}

// DescriptionSuccess preserves field alignment while highlighting a known success.
func DescriptionSuccess(theme *Theme, label, value string) string {
	return descriptionLabel(theme, label) + theme.Success.Render(Safe(value))
}

func descriptionLabel(theme *Theme, label string) string {
	label = Clip(Safe(label), descriptionLabelWidth)
	padding := min(descriptionLabelWidth, ansi.StringWidth(label))
	return theme.Dim.Render(label + descriptionPadding[padding:])
}
