package processes

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestResourceCardsAlignValuesAndKeepHonestScales(t *testing.T) {
	t.Parallel()
	cpuHistory := &resourceHistory{}
	cpuHistory.append(resourceSample{cpuPercent: 275, cpuKnown: true})
	cpuHistory.append(resourceSample{cpuPercent: 50, cpuKnown: true})
	rssHistory := &resourceHistory{}
	rssHistory.append(resourceSample{rssBytes: 16 << 20, rssKnown: true})
	rssHistory.append(resourceSample{rssBytes: 8 << 20, rssKnown: true})
	rssMissing := &resourceHistory{}
	rssMissing.append(resourceSample{rssBytes: 16 << 20, rssKnown: true})
	rssMissing.append(resourceSample{})
	for _, test := range []struct {
		cpu                    *float64
		rss                    *uint64
		history                *resourceHistory
		name                   string
		label, value, axis     string
		filled, empty, unknown int
		metric                 resourceMetric
	}{
		{name: "cpu-unknown", label: "CPU", value: "—", axis: "unavailable", unknown: 16},
		{name: "cpu-zero", cpu: new(0.0), label: "CPU", value: "0.0%", axis: "0–100%", empty: 16},
		{name: "cpu-over-core", cpu: new(2.75), label: "CPU", value: "275.0%", axis: "0–300%", filled: 15, empty: 1},
		{name: "cpu-selected-peak", cpu: new(0.5), history: cpuHistory, label: "CPU", value: "50.0%", axis: "0–300%", filled: 3, empty: 13},
		{name: "cpu-nan", cpu: new(math.NaN()), label: "CPU", value: "—", axis: "unavailable", unknown: 16},
		{name: "cpu-percentage-overflow", cpu: new(math.MaxFloat64), label: "CPU", value: "—", axis: "unavailable", unknown: 16},
		{name: "rss-unknown", metric: resourceRSS, label: "RSS", value: "—", axis: "unavailable", unknown: 16},
		{name: "rss-zero", metric: resourceRSS, rss: new(uint64(0)), label: "RSS", value: "0 B", axis: "0–0 B", empty: 16},
		{name: "rss-selected-peak", metric: resourceRSS, rss: new(uint64(8 << 20)), history: rssHistory, label: "RSS Δ −8.0 MiB", value: "8.0 MiB", axis: "0–16.0 MiB", filled: 8, empty: 8},
		{name: "rss-gap-after-peak", metric: resourceRSS, history: rssMissing, label: "RSS", value: "—", axis: "0–16.0 MiB", unknown: 16},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model := resourceVisualFixture()
			process := resourceVisualProcess(42, 7)
			process.CpuCores, process.RssBytes = test.cpu, test.rss
			lines := model.resourceCard(process, test.history, test.metric, 32, 7)
			assertResourceCardGeometry(t, lines, [2]int{32, 7}, true)
			if !strings.HasPrefix(lines[0], test.label) || !strings.HasSuffix(lines[0], test.value) {
				t.Fatalf("compact header lost label or right-aligned value: %q", lines)
			}
			if strings.Count(lines[1], "▰") != test.filled || strings.Count(lines[1], "▱") != test.empty ||
				strings.Count(lines[1], "·") != test.unknown {
				t.Fatalf("current meter changed presence, zero, or scale: %q", lines[1])
			}
			assertResourceCardScale(t, lines, test.metric, test.axis)
		})
	}
}

func assertResourceCardScale(t *testing.T, lines []string, metric resourceMetric, axis string) {
	t.Helper()
	footer := lines[len(lines)-1]
	if !strings.Contains(footer, axis) {
		t.Fatalf("card lost explicit scale %q: %q", axis, footer)
	}
	switch metric {
	case resourceCPU:
		if !strings.Contains(footer, "100%=1 logical core") {
			t.Fatalf("CPU units became host-normalized or implicit: %q", footer)
		}
	case resourceRSS:
		if !strings.Contains(footer, "selected peak") || strings.Contains(strings.Join(lines, "\n"), "%") {
			t.Fatalf("RSS card implied host usage instead of selected-process peak: %q", lines)
		}
	}
}

func assertResourceCardGeometry(t *testing.T, lines []string, size [2]int, noColor bool) {
	t.Helper()
	if len(lines) != min(size[1], maxPaneHeight) {
		t.Fatalf("resource card size %v returned %d rows", size, len(lines))
	}
	for row, line := range lines {
		if got, want := ansi.StringWidth(line), min(size[0], maxPaneWidth); got != want {
			t.Fatalf("resource card size %v row %d: got %d cells, want %d", size, row, got, want)
		}
		if noColor && strings.Contains(line, "\x1b") {
			t.Fatalf("colorless resource card emitted styling: %q", line)
		}
	}
}

func TestResourceGraphRSSRetainsRealZeroGapAndPeakColumns(t *testing.T) {
	t.Parallel()
	history := &resourceHistory{}
	history.append(resourceSample{rssKnown: true})
	history.append(resourceSample{})
	history.append(resourceSample{rssBytes: 8 << 20, rssKnown: true})
	history.append(resourceSample{rssBytes: 16 << 20, rssKnown: true})
	graph := resourceGraph(history, resourceRSS, 16<<20, 6, 2)
	if graph[0] != "     █" || graph[1] != "  ─·██" {
		t.Fatalf("RSS history fabricated, interpolated, or dropped real observations: %q", graph)
	}
}

func TestResourceCardExactCellGeometryAcrossThemes(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name          string
		dark, noColor bool
	}{
		{name: "light-colorless", noColor: true},
		{name: "dark-colorless", dark: true, noColor: true},
		{name: "light-color"},
		{name: "dark-color", dark: true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			for _, metric := range []struct {
				name   string
				metric resourceMetric
			}{
				{name: "CPU", metric: resourceCPU},
				{name: "RSS", metric: resourceRSS},
			} {
				t.Run(metric.name, func(t *testing.T) {
					t.Parallel()
					testResourceCardSizes(t, metric.metric, mode.dark, mode.noColor)
				})
			}
		})
	}
}

func testResourceCardSizes(t *testing.T, metric resourceMetric, dark, noColor bool) {
	t.Helper()
	for _, size := range [][2]int{{0, 0}, {0, 3}, {1, 1}, {2, 2}, {3, 3}, {7, 8}, {28, 6}, {31, 13}, {78, 16}, {110, 32}, {254, 76}, {510, 196}, {math.MaxInt, math.MaxInt}} {
		t.Run(strconv.Itoa(size[0])+"x"+strconv.Itoa(size[1]), func(t *testing.T) {
			t.Parallel()
			model := resourceVisualFixture()
			model.theme = ui.NewTheme(dark, noColor)
			lines := model.resourceCard(
				model.selectedRow().Record.GetProcess(),
				&model.history,
				metric,
				size[0],
				size[1],
			)
			assertResourceCardGeometry(t, lines, size, noColor)
		})
	}
}

func TestResourceInspectorColorlessTerminalSizes(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 24}, {120, 40}, {240, 40}, {320, 80}, {512, 200}} {
		t.Run(strconv.Itoa(size[0])+"x"+strconv.Itoa(size[1]), func(t *testing.T) {
			t.Parallel()
			model := resourceVisualFixture()
			model.Resize(size[0], size[1])
			content := model.View().Content
			assertProcessPaneBounds(t, content, size)
			if strings.Contains(content, "\x1b") {
				t.Fatal("colorless process inspector emitted terminal styling")
			}
		})
	}
}

func TestResourceCardLargeCoreScaleStaysExplicitAtNarrowWidth(t *testing.T) {
	t.Parallel()
	model := resourceVisualFixture()
	process := resourceVisualProcess(42, 7)
	process.CpuCores = new(128.75)
	lines := model.resourceCard(process, nil, resourceCPU, 28, 6)
	if !strings.HasSuffix(lines[0], "12875.0%") ||
		!strings.Contains(lines[len(lines)-1], "0–12900%") ||
		!strings.Contains(lines[len(lines)-1], "100%=1 core") ||
		strings.Contains(lines[len(lines)-1], "…") {
		t.Fatalf("narrow card hid or clamped a many-core value or scale: %q", lines)
	}
}
