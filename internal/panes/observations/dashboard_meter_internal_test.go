package observations

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestDashboardSegmentedCPUMetersKeepUnknownAndMeasuredZeroDistinct(t *testing.T) {
	t.Parallel()
	model := New(ui.NewTheme(false, true), pane.Overview)
	host := &v1.Host{LogicalCpus: 1, Cpus: []*v1.CPU{{Index: aggregateCPU}, {Index: 0}}}
	unknown := strings.Split(model.cpuDashboard(host, model.summarizeCPU(host), 32, 8), "\n")
	if strings.Count(unknown[1], "·") != 16 || strings.Contains(unknown[1], "▰") ||
		!strings.Contains(unknown[0], "sampling ?") {
		t.Fatalf("missing aggregate counters became measured activity: %q", unknown)
	}
	core := model.cpuCoreCell(host.GetCpus()[1], 32)
	if strings.Count(core, "·") != 9 || !strings.Contains(core, "?") || strings.Contains(core, "0.0%") {
		t.Fatalf("missing per-core counters became measured zero: %q", core)
	}
	model.cpuRates = map[uint32]float64{aggregateCPU: 0, 0: 0}
	zero := strings.Split(model.cpuDashboard(host, model.summarizeCPU(host), 32, 8), "\n")
	if strings.Count(zero[1], "▱") != 16 || strings.Contains(zero[1], "·") || !strings.Contains(zero[0], "0.0%") {
		t.Fatalf("measured aggregate zero became missing or active: %q", zero)
	}
	core = model.cpuCoreCell(host.GetCpus()[1], 32)
	if strings.Count(core, "▱") != 9 || strings.Contains(core, "·") || !strings.Contains(core, "0.0%") {
		t.Fatalf("measured per-core zero became missing or active: %q", core)
	}
}

func TestDashboardSegmentedMemoryKeepsNativeCapacityValidity(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, value            string
		total, available       uint64
		filled, empty, unknown int
	}{
		{name: "missing-total", available: 25, value: "unknown", unknown: 16},
		{name: "missing-available", total: 100, value: "unknown", unknown: 16},
		{name: "invalid-denominator", total: 100, available: 101, value: "unknown", unknown: 16},
		{name: "measured-zero", total: 100, available: 100, value: "0 B · 0.0%", empty: 16},
		{name: "measured-used", total: 100, available: 25, value: "75 B · 75.0%", filled: 12, empty: 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model := New(ui.NewTheme(false, true), pane.Overview)
			host := &v1.Host{MemoryTotalBytes: test.total, MemoryAvailableBytes: test.available}
			lines := strings.Split(model.memoryDashboard(host, 32, 5), "\n")
			if len(lines) != 5 || !strings.Contains(lines[0], test.value) {
				t.Fatalf("native used-memory meaning changed: %q", lines)
			}
			if strings.Count(lines[1], "▰") != test.filled || strings.Count(lines[1], "▱") != test.empty ||
				strings.Count(lines[1], "·") != test.unknown {
				t.Fatalf("native missingness or denominator changed: %q", lines[1])
			}
			if !strings.Contains(lines[2], "Total") || !strings.Contains(lines[3], "Available") {
				t.Fatalf("native capacity labels disappeared: %q", lines)
			}
			if ansi.StringWidth(lines[1]) != 32 || strings.Contains(strings.Join(lines, "\n"), "\x1b") {
				t.Fatal("colorless memory meter escaped its terminal allocation")
			}
		})
	}
}

func TestSegmentedOverviewExactGeometryAcrossThemes(t *testing.T) {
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
		for _, size := range [][2]int{{80, 24}, {120, 40}, {240, 40}, {320, 80}, {512, 200}, {44, 12}, {2, 3}, {1, 1}, {0, 0}} {
			t.Run(mode.name+"/"+strconv.Itoa(size[0])+"x"+strconv.Itoa(size[1]), func(t *testing.T) {
				t.Parallel()
				model := segmentedDashboardFixture(ui.NewTheme(mode.dark, mode.noColor))
				model.Resize(size[0], size[1])
				content := model.View().Content
				assertAllocation(t, content, size[0], size[1])
				if mode.noColor && strings.Contains(content, "\x1b") {
					t.Fatal("colorless overview emitted terminal styling")
				}
			})
		}
	}
}

func segmentedDashboardFixture(theme *ui.Theme) *Model {
	model := New(theme, pane.Overview)
	model.metadata = &v1.Batch{Metadata: &v1.Metadata{Source: "fixture-native", ObservedUnixNano: int64(time.Second)}}
	before := &v1.Record{Id: "host", Value: &v1.Record_Host{Host: &v1.Host{
		Hostname: "node", LogicalCpus: 2, MemoryTotalBytes: 16 << 30, MemoryAvailableBytes: 4 << 30,
		Cpus: []*v1.CPU{
			{Index: aggregateCPU, UserNs: 200, IdleNs: 200},
			{Index: 0, UserNs: 100, IdleNs: 100},
			{Index: 1, UserNs: 100, IdleNs: 100},
		},
	}}}
	after := &v1.Record{Id: "host", Value: &v1.Record_Host{Host: &v1.Host{
		Hostname: "node", LogicalCpus: 2, MemoryTotalBytes: 16 << 30, MemoryAvailableBytes: 4 << 30,
		Cpus: []*v1.CPU{
			{Index: aggregateCPU, UserNs: 300, IdleNs: 300},
			{Index: 0, UserNs: 125, IdleNs: 175},
			{Index: 1, UserNs: 175, IdleNs: 125},
		},
	}}}
	model.updateCPU([]*v1.Record{before})
	model.metadata.Metadata.ObservedUnixNano += int64(time.Second)
	model.updateCPU([]*v1.Record{after})
	model.rebuild([]*v1.Record{after})
	return model
}
