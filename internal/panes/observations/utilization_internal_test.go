package observations

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestUtilizationHistoryRollsOverWithoutChangingSamples(t *testing.T) {
	t.Parallel()
	var history utilizationHistory
	const extra = 7
	for index := range utilizationHistoryCapacity + extra {
		history.append(float64(index%percentScale)/percentScale, int64(index+1)*int64(time.Second))
	}
	if history.count != utilizationHistoryCapacity {
		t.Fatalf("retained %d samples; want %d", history.count, utilizationHistoryCapacity)
	}
	for index := range history.count {
		original := index + extra
		sample := history.at(index)
		if sample.observed != int64(original+1)*int64(time.Second) ||
			math.Abs(sample.fraction-float64(original%percentScale)/percentScale) > 1e-9 {
			t.Fatalf("retained sample %d changed: %+v", index, sample)
		}
	}
}

func TestUtilizationUsesNativeTimestampsAndDoesNotPrefill(t *testing.T) {
	t.Parallel()
	var history utilizationHistory
	first := int64(time.Second)
	history.append(0.25, first)
	text := history.render(ui.NewTheme(true, true), 25, 6)
	if strings.Count(text, "●") != 1 || strings.ContainsAny(text, "━│") {
		t.Fatalf("one real sample fabricated a history segment:\n%s", text)
	}
	history.append(0.5, first+int64(time.Second))
	history.append(0.75, first+int64(10*time.Second))
	window := history.window(25)
	if window.firstObserved != first || window.span != int64(10*time.Second) ||
		window.column(1, history.at(1).observed, 21) != 2 {
		t.Fatalf("native observation spacing changed: %+v", window)
	}
	history.append(0.4, first)
	if history.count != 1 || history.at(0).observed != first {
		t.Fatal("native clock rollback retained an invented continuous trace")
	}
}

func TestUtilizationKeepsInitialAndInvalidCPUDeltasUnknown(t *testing.T) {
	t.Parallel()
	model := New(ui.NewTheme(true, true), pane.Overview)
	model.metadata = &v1.Batch{Metadata: &v1.Metadata{ObservedUnixNano: int64(time.Second)}}
	model.updateCPU([]*v1.Record{utilizationHostRecord(100, 100)})
	if model.cpuUtilization().length() != 0 || model.memoryUtilization().length() != 1 {
		t.Fatal("first CPU counter sample produced a utilization delta")
	}
	model.metadata.Metadata.ObservedUnixNano += int64(time.Second)
	model.updateCPU([]*v1.Record{utilizationHostRecord(170, 130)})
	if model.cpuUtilization().length() != 1 || model.cpuUtilization().at(0).observed != int64(2*time.Second) {
		t.Fatal("valid CPU delta lost its native observation timestamp")
	}
	model.metadata.Metadata.ObservedUnixNano += int64(time.Second)
	model.updateCPU([]*v1.Record{utilizationHostRecord(1, 0)})
	if model.cpuUtilization().length() != 0 {
		t.Fatal("reset CPU counter became a measured utilization sample")
	}
}

func TestUtilizationGapAndSessionReset(t *testing.T) {
	t.Parallel()
	t.Run("gap", func(t *testing.T) {
		t.Parallel()
		model := measuredUtilizationModel()
		model.observeLoss(&v1.Batch{Kind: v1.EventKind_GAP, Sequence: 2})
		if model.cpuUtilization().length() != 0 || model.memoryUtilization().length() != 0 ||
			model.previousHost != nil {
			t.Fatal("gap retained a continuous utilization history")
		}
	})
	t.Run("session disconnected", func(t *testing.T) {
		t.Parallel()
		model := measuredUtilizationModel()
		model.Bind(nil)
		if model.utilization != nil || model.previousHost != nil {
			t.Fatal("session disconnect retained utilization storage")
		}
	})
	t.Run("pane closed", func(t *testing.T) {
		t.Parallel()
		model := measuredUtilizationModel()
		model.Close()
		if model.utilization != nil || model.previousHost != nil {
			t.Fatal("inactive pane retained utilization storage")
		}
	})
}

func TestUtilizationStorageIsLazyAndOverviewOwned(t *testing.T) {
	t.Parallel()
	for _, destination := range []pane.ID{pane.Overview, pane.Network, pane.Identity, pane.Capabilities, pane.Diagnostics} {
		t.Run(destination.String(), func(t *testing.T) {
			t.Parallel()
			model := New(ui.NewTheme(true, true), destination)
			model.recordUtilization(&v1.Host{})
			if model.utilization != nil {
				t.Fatal("missing measurements allocated utilization storage")
			}
			model.recordUtilization(utilizationHostRecord(100, 100).GetHost())
			if destination != pane.Overview {
				if model.utilization != nil {
					t.Fatal("non-Overview destination allocated utilization storage")
				}
				return
			}
			assertStableUtilizationStorage(t, model)
		})
	}
}

func assertStableUtilizationStorage(t *testing.T, model *Model) {
	t.Helper()
	storage := model.utilization
	if storage == nil {
		t.Fatal("valid native memory ratio did not start history")
	}
	for range utilizationHistoryCapacity + 1 {
		model.recordUtilization(utilizationHostRecord(100, 100).GetHost())
		if model.utilization != storage {
			t.Fatal("new sample replaced fixed utilization storage")
		}
	}
}

func TestUtilizationPlotBoundsWithCollapsedTimestampColumns(t *testing.T) {
	t.Parallel()
	var history utilizationHistory
	history.append(0, int64(time.Second))
	history.append(1, int64(time.Second)+1)
	history.append(0.5, int64(11*time.Second))
	text := history.render(ui.NewTheme(true, true), 25, 6)
	lines := strings.Split(text, "\n")
	if len(lines) != 6 {
		t.Fatalf("history rendered %d rows; want 6", len(lines))
	}
	for _, line := range lines {
		if width := ansi.StringWidth(line); width != 25 {
			t.Fatalf("history row used %d columns; want 25", width)
		}
	}
}

func TestUtilizationDashboardAllocations(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name                   string
		width, height, samples int
	}{
		{name: "compact first sample", width: 78, height: 21},
		{name: "compact measured", width: 78, height: 21, samples: 3},
		{name: "wide measured", width: 118, height: 37, samples: 3},
		{name: "wide rollover", width: 118, height: 37, samples: utilizationHistoryCapacity + 7},
	}
	for _, entry := range cases {
		for _, details := range []bool{false, true} {
			name := entry.name
			if details {
				name += "/details"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				model := utilizationDashboardModel(entry.samples)
				model.details = details
				model.Resize(entry.width, entry.height)
				assertAllocation(t, model.View().Content, entry.width, entry.height)
			})
		}
	}
}

func utilizationDashboardModel(samples int) *Model {
	model := presentationModel(pane.Overview, 0)
	var records []*v1.Record
	for index := 0; index <= samples; index++ {
		model.metadata.Metadata.ObservedUnixNano = int64(index+1) * int64(time.Second)
		records = []*v1.Record{utilizationHostRecord(100+uint64(index)*70, 100+uint64(index)*30)}
		model.updateCPU(records)
	}
	model.rebuild(records)
	return model
}

func measuredUtilizationModel() *Model {
	model := New(ui.NewTheme(true, true), pane.Overview)
	model.metadata = &v1.Batch{Metadata: &v1.Metadata{ObservedUnixNano: int64(time.Second)}}
	model.updateCPU([]*v1.Record{utilizationHostRecord(100, 100)})
	model.metadata.Metadata.ObservedUnixNano += int64(time.Second)
	model.updateCPU([]*v1.Record{utilizationHostRecord(170, 130)})
	return model
}

func utilizationHostRecord(user, idle uint64) *v1.Record {
	return &v1.Record{Id: "host", Value: &v1.Record_Host{Host: &v1.Host{
		Hostname: "node", LogicalCpus: 1, MemoryTotalBytes: 100, MemoryAvailableBytes: 25,
		Cpus: []*v1.CPU{{Index: aggregateCPU, UserNs: user, IdleNs: idle}},
	}}}
}
