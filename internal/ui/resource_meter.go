package ui

import (
	"image/color"
	"math"
	"strings"

	"charm.land/lipgloss/v2"
)

// ResourceMeterKind selects a semantic resource ramp.
type ResourceMeterKind uint8

const (
	ResourceCPU ResourceMeterKind = iota
	ResourceMemory
)

const (
	resourceMeterGradeCount   = 5
	resourceMeterBlendSteps   = resourceMeterGradeCount - 1
	resourceMeterHalfBlend    = resourceMeterBlendSteps / 2
	resourceMeterSegmentWidth = 2
	resourceMeterGlyphBytes   = len("▰")
)

// ResourceMeter renders independent segments using the current semantic theme.
// Memory uses a cool ramp: a selected-process peak does not mean host pressure.
type ResourceMeter struct {
	active [resourceMeterGradeCount]lipgloss.Style
	dim    lipgloss.Style
}

// NewResourceMeter prepares reusable resource colors without retaining samples.
func NewResourceMeter(theme *Theme, kind ResourceMeterKind) ResourceMeter {
	palette := ResourceMeter{dim: theme.Dim}
	if kind == ResourceMemory {
		palette.active = [resourceMeterGradeCount]lipgloss.Style{
			theme.Accent,
			blendResourceStyle(&theme.Accent, &theme.Success, 1, resourceMeterBlendSteps),
			blendResourceStyle(&theme.Accent, &theme.Success, resourceMeterHalfBlend, resourceMeterBlendSteps),
			blendResourceStyle(&theme.Accent, &theme.Success, resourceMeterBlendSteps-1, resourceMeterBlendSteps),
			theme.Success,
		}
		return palette
	}
	palette.active = [resourceMeterGradeCount]lipgloss.Style{
		theme.Success,
		blendResourceStyle(&theme.Success, &theme.Accent, 1, resourceMeterHalfBlend),
		theme.Accent,
		theme.Warning,
		theme.Danger,
	}
	return palette
}

func blendResourceStyle(from, to *lipgloss.Style, numerator, denominator uint32) lipgloss.Style {
	low, high := from.GetForeground(), to.GetForeground()
	if _, absent := low.(lipgloss.NoColor); absent {
		return *from
	}
	if _, absent := high.(lipgloss.NoColor); absent {
		return *from
	}
	if denominator == 0 {
		return *from
	}
	numerator = min(numerator, denominator)
	lowWeight, highWeight, weightSum := uint64(denominator-numerator), uint64(numerator), uint64(denominator)
	lr, lg, lb, la := low.RGBA()
	hr, hg, hb, ha := high.RGBA()
	mix := func(low, high uint32) uint16 {
		mixed := (lowWeight*uint64(low) + highWeight*uint64(high)) / weightSum
		if mixed > math.MaxUint16 {
			return math.MaxUint16
		}
		return uint16(mixed)
	}
	return lipgloss.NewStyle().Foreground(color.RGBA64{
		R: mix(lr, hr), G: mix(lg, hg), B: mix(lb, hb), A: mix(la, ha),
	})
}

// Render keeps a real gutter between segments, including without terminal colors.
// Negative or nonfinite fractions are unknown; measured zero remains distinct.
func (palette *ResourceMeter) Render(fraction float64, width int) string {
	width = min(max(width, 0), frameMaximumWidth)
	if width == 0 {
		return ""
	}
	segments := (width + resourceMeterSegmentWidth - 1) / resourceMeterSegmentWidth
	known := fraction >= 0 && !math.IsNaN(fraction) && !math.IsInf(fraction, 0)
	filled := 0
	if known {
		filled = int(math.Round(min(fraction, 1) * float64(segments)))
	}
	var out strings.Builder
	out.Grow(width * resourceMeterGlyphBytes)
	for start := 0; start < segments; {
		end, style, glyph := segments, &palette.dim, "▱"
		if !known {
			glyph = "·"
		} else if start < filled {
			grade := start * len(palette.active) / segments
			end = min(filled, ((grade+1)*segments+len(palette.active)-1)/len(palette.active))
			style, glyph = &palette.active[grade], "▰"
		}
		run := strings.Repeat(glyph+" ", end-start)
		if end == segments && width%resourceMeterSegmentWidth != 0 {
			run = strings.TrimSuffix(run, " ")
		}
		out.WriteString(style.Render(run))
		start = end
	}
	return out.String()
}

// HistoryLine grades locally generated history heights while gaps and zero stay dim.
func (palette *ResourceMeter) HistoryLine(line string, row, height int) string {
	grade := (height - row - 1) * (len(palette.active) - 1) / max(1, height-1)
	style := &palette.active[min(max(grade, 0), len(palette.active)-1)]
	if !strings.ContainsAny(line, "·─") {
		return style.Render(line)
	}
	var out strings.Builder
	out.Grow(len(line))
	start := 0
	for index, glyph := range line {
		var marker string
		switch glyph {
		case '·':
			marker = "·"
		case '─':
			marker = "─"
		default:
			continue
		}
		if index > start {
			out.WriteString(style.Render(line[start:index]))
		}
		out.WriteString(palette.dim.Render(marker))
		start = index + len(marker)
	}
	if start < len(line) {
		out.WriteString(style.Render(line[start:]))
	}
	return out.String()
}
