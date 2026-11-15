package ui

import (
	"image/color"
	"math"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestResourceMeterSegmentsDistinguishUnknownZeroAndActivity(t *testing.T) {
	t.Parallel()
	for _, kind := range []ResourceMeterKind{ResourceCPU, ResourceMemory} {
		meter := NewResourceMeter(NewTheme(false, true), kind)
		for _, test := range []struct {
			name, want string
			fraction   float64
		}{
			{name: "unknown", fraction: -1, want: "· · · · · ·"},
			{name: "nan", fraction: math.NaN(), want: "· · · · · ·"},
			{name: "infinite", fraction: math.Inf(1), want: "· · · · · ·"},
			{name: "zero", want: "▱ ▱ ▱ ▱ ▱ ▱"},
			{name: "sub-segment", fraction: 0.001, want: "▱ ▱ ▱ ▱ ▱ ▱"},
			{name: "half", fraction: 0.5, want: "▰ ▰ ▰ ▱ ▱ ▱"},
			{name: "full", fraction: 1, want: "▰ ▰ ▰ ▰ ▰ ▰"},
			{name: "over-scale", fraction: 2.75, want: "▰ ▰ ▰ ▰ ▰ ▰"},
		} {
			if got := meter.Render(test.fraction, 11); got != test.want {
				t.Fatalf("kind %d %s = %q, want %q", kind, test.name, got, test.want)
			}
		}
	}
}

func TestResourceMeterGradesFollowDarkAndLightSemanticThemes(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name string
		dark bool
	}{
		{name: "light"},
		{name: "dark", dark: true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			theme := NewTheme(mode.dark, false)
			cpu := NewResourceMeter(theme, ResourceCPU)
			memory := NewResourceMeter(theme, ResourceMemory)
			assertResourceMeterSemanticColors(t, &cpu, &memory, theme)
			for _, meter := range []*ResourceMeter{&cpu, &memory} {
				assertResourceMeterGrades(t, meter)
				assertResourceMeterInactiveStyles(t, meter, &theme.Dim)
			}
			if cpu.Render(1, 19) == memory.Render(1, 19) {
				t.Fatal("CPU and memory lost their distinct visual ramps")
			}
		})
	}
}

func TestResourceMeterExactCellWidthsAndColorlessOutput(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name          string
		dark, noColor bool
	}{
		{name: "plain-light", noColor: true},
		{name: "plain-dark", dark: true, noColor: true},
		{name: "light"},
		{name: "dark", dark: true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			for _, kind := range []ResourceMeterKind{ResourceCPU, ResourceMemory} {
				meter := NewResourceMeter(NewTheme(mode.dark, mode.noColor), kind)
				assertResourceMeterCellWidths(t, &meter, kind, mode.noColor)
			}
		})
	}
}

func TestResourceMeterHistoryGradesKeepGapsAndMeasuredZeroDim(t *testing.T) {
	t.Parallel()
	for _, noColor := range []bool{false, true} {
		for _, kind := range []ResourceMeterKind{ResourceCPU, ResourceMemory} {
			meter := NewResourceMeter(NewTheme(true, noColor), kind)
			const line = "  ─▄·█"
			want := meter.active[2].Render("  ") + meter.dim.Render("─") +
				meter.active[2].Render("▄") + meter.dim.Render("·") + meter.active[2].Render("█")
			if got := meter.HistoryLine(line, 1, 3); got != want || ansi.Strip(got) != line {
				t.Fatalf("history changed a real zero, gap, height, or cell: %q", got)
			}
			if got := meter.HistoryLine(" █", 0, 3); got != meter.active[4].Render(" █") {
				t.Fatalf("history top lost its high grade: %q", got)
			}
			if got := meter.HistoryLine(" ▂", 2, 3); got != meter.active[0].Render(" ▂") {
				t.Fatalf("history baseline lost its low grade: %q", got)
			}
		}
	}
}

func TestBlendResourceStyleKeepsRGBAChannelsBounded(t *testing.T) {
	t.Parallel()
	from := lipgloss.NewStyle().Foreground(color.RGBA64{
		R: math.MaxUint16, B: math.MaxUint16, A: math.MaxUint16,
	})
	to := lipgloss.NewStyle().Foreground(color.RGBA64{
		G: math.MaxUint16, B: math.MaxUint16, A: math.MaxUint16,
	})
	for _, test := range []struct {
		name                   string
		want                   [4]uint32
		numerator, denominator uint32
	}{
		{
			name: "quarter", numerator: 1, denominator: 4,
			want: [4]uint32{49151, 16383, math.MaxUint16, math.MaxUint16},
		},
		{
			name: "half", numerator: 1, denominator: 2,
			want: [4]uint32{32767, 32767, math.MaxUint16, math.MaxUint16},
		},
		{
			name: "three-quarters", numerator: 3, denominator: 4,
			want: [4]uint32{16383, 49151, math.MaxUint16, math.MaxUint16},
		},
		{
			name: "large-weights", numerator: math.MaxUint32 - 1, denominator: math.MaxUint32,
			want: [4]uint32{0, 65534, math.MaxUint16, math.MaxUint16},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			style := blendResourceStyle(&from, &to, test.numerator, test.denominator)
			if got := meterColor(&style); got != test.want {
				t.Fatalf("blended channels = %v, want %v", got, test.want)
			}
		})
	}
}

func assertResourceMeterSemanticColors(t *testing.T, cpu, memory *ResourceMeter, theme *Theme) {
	t.Helper()
	if meterColor(&cpu.active[0]) != meterColor(&theme.Success) ||
		meterColor(&cpu.active[2]) != meterColor(&theme.Accent) ||
		meterColor(&cpu.active[3]) != meterColor(&theme.Warning) ||
		meterColor(&cpu.active[4]) != meterColor(&theme.Danger) {
		t.Fatal("CPU grades ignored the current semantic theme")
	}
	if meterColor(&memory.active[0]) != meterColor(&theme.Accent) ||
		meterColor(&memory.active[4]) != meterColor(&theme.Success) {
		t.Fatal("memory grades ignored the current cool semantic endpoints")
	}
}

func assertResourceMeterGrades(t *testing.T, meter *ResourceMeter) {
	t.Helper()
	colors := make(map[[4]uint32]bool)
	full := meter.Render(1, 19)
	for grade := range meter.active {
		style := &meter.active[grade]
		colors[meterColor(style)] = true
		run := "▰ ▰ "
		if grade == len(meter.active)-1 {
			run = "▰ ▰"
		}
		if !strings.Contains(full, style.Render(run)) {
			t.Fatalf("omitted grade %d: %q", grade, full)
		}
	}
	if len(colors) != len(meter.active) {
		t.Fatalf("collapsed the graded ramp into %d colors", len(colors))
	}
}

func assertResourceMeterInactiveStyles(t *testing.T, meter *ResourceMeter, dim *lipgloss.Style) {
	t.Helper()
	if !strings.HasSuffix(meter.Render(0.5, 19), dim.Render("▱ ▱ ▱ ▱ ▱")) {
		t.Fatal("unfilled segments did not use the theme's dim style")
	}
	if got := meter.Render(-1, 19); got != dim.Render("· · · · · · · · · ·") {
		t.Fatalf("unknown meter acquired activity or a utilization color: %q", got)
	}
	if got := meter.Render(0, 19); got != dim.Render("▱ ▱ ▱ ▱ ▱ ▱ ▱ ▱ ▱ ▱") {
		t.Fatalf("measured zero acquired activity or a utilization color: %q", got)
	}
}

func assertResourceMeterCellWidths(t *testing.T, meter *ResourceMeter, kind ResourceMeterKind, noColor bool) {
	t.Helper()
	for _, width := range []int{-2, 0, 1, 2, 3, 4, 7, 28, 79, 110, 239, 510, 512, math.MaxInt} {
		for _, fraction := range []float64{-1, 0, 0.001, 0.5, 1, 2.75, math.NaN(), math.Inf(-1)} {
			got := meter.Render(fraction, width)
			if actual, want := ansi.StringWidth(got), min(max(width, 0), frameMaximumWidth); actual != want {
				t.Fatalf("kind=%d width=%d fraction=%v: got %d cells, want %d", kind, width, fraction, actual, want)
			}
			if noColor && strings.Contains(got, "\x1b") {
				t.Fatalf("colorless meter emitted terminal styling: %q", got)
			}
		}
	}
}

func meterColor(style *lipgloss.Style) [4]uint32 {
	r, g, b, a := style.GetForeground().RGBA()
	return [4]uint32{r, g, b, a}
}
