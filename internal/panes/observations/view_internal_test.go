package observations

import (
	"context"
	"io"
	"math"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestObservationViewsFillAllocation(t *testing.T) {
	t.Parallel()
	sizes := [][2]int{{80, 21}, {120, 37}, {78, 21}, {118, 37}, {44, 12}, {26, 8}, {2, 3}, {1, 1}, {0, 0}}
	for _, destination := range []pane.ID{pane.Overview, pane.Network, pane.Identity, pane.Capabilities, pane.Diagnostics} {
		for active, view := range destinationViews(destination) {
			for _, size := range sizes {
				for _, details := range []bool{false, true} {
					name := destination.String() + "/" + view.name + "/" + strconv.Itoa(size[0]) + "x" +
						strconv.Itoa(size[1]) + "/details=" + strconv.FormatBool(details)
					t.Run(name, func(t *testing.T) {
						t.Parallel()
						model := presentationModel(destination, active)
						model.details = details
						model.Resize(size[0], size[1])
						assertAllocation(t, model.View().Content, size[0], size[1])
						model.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
						assertAllocation(t, model.View().Content, size[0], size[1])
						model.Update(tea.KeyPressMsg{Code: 'x', Text: "no-matching-record"})
						assertAllocation(t, model.View().Content, size[0], size[1])
						model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
						assertAllocation(t, model.View().Content, size[0], size[1])
					})
				}
			}
		}
	}
}

func TestNativeUsageRequiresReportedCapacity(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name             string
		total, available uint64
		used             uint64
		fraction         float64
		valid            bool
	}{
		{name: "missing total", available: 1},
		{name: "ambiguous zero available", total: 100},
		{name: "invalid available", total: 100, available: 101},
		{name: "reported empty", total: 100, available: 100, valid: true},
		{name: "reported usage", total: 100, available: 25, used: 75, fraction: 0.75, valid: true},
		{name: "large capacity", total: math.MaxUint64, available: math.MaxUint64, valid: true},
	}
	for _, entry := range cases {
		t.Run(entry.name, func(t *testing.T) {
			t.Parallel()
			usage := nativeUsage(entry.total, entry.available)
			if usage.valid != entry.valid || usage.used != entry.used {
				t.Fatalf("usage = %v, %d, %v; want %v, %d, %v", usage.fraction, usage.used, usage.valid,
					entry.fraction, entry.used, entry.valid)
			}
			if !usage.valid && usage.fraction >= 0 {
				t.Fatalf("missing native counter produced measured fraction %v", usage.fraction)
			}
			if usage.valid && math.Abs(usage.fraction-entry.fraction) > 1e-9 {
				t.Fatalf("fraction = %v; want %v", usage.fraction, entry.fraction)
			}
		})
	}
}

func TestDashboardDisplaysOnlyMeasuredCPUAndMemoryRatios(t *testing.T) {
	t.Parallel()
	model := presentationModel(pane.Overview, 0)
	model.Resize(80, 21)
	before := &v1.Host{Cpus: []*v1.CPU{{Index: aggregateCPU, UserNs: 100, IdleNs: 100}}}
	after := &v1.Host{
		Hostname: "node", LogicalCpus: 1, MemoryTotalBytes: 100, MemoryAvailableBytes: 25,
		Cpus: []*v1.CPU{{Index: aggregateCPU, UserNs: 170, IdleNs: 130}},
	}
	beforeRecord := &v1.Record{Id: "host", Value: &v1.Record_Host{Host: before}}
	afterRecord := &v1.Record{Id: "host", Value: &v1.Record_Host{Host: after}}
	model.updateCPU([]*v1.Record{beforeRecord})
	if len(model.cpuRates) != 0 {
		t.Fatal("first CPU sample produced a rate")
	}
	model.updateCPU([]*v1.Record{afterRecord})
	model.rebuild([]*v1.Record{afterRecord})
	text := model.View().Content
	if !strings.Contains(text, "70.0%") || !strings.Contains(text, "75.0%") {
		t.Fatalf("measured CPU or memory ratio missing:\n%s", text)
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if selected := model.selected(); selected == nil || selected.metric != "Platform" {
		t.Fatalf("dashboard navigation did not select next metric: %v", selected)
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !model.details || !strings.Contains(model.View().Content, "Details") {
		t.Fatal("dashboard selection did not open detail panel")
	}
}

func TestUncertaintyBadgesTrackActiveDataset(t *testing.T) {
	t.Parallel()
	model := presentationModel(pane.Overview, 0)
	model.resyncs = 3
	model.observeLoss(&v1.Batch{Kind: v1.EventKind_GAP, Sequence: 2})
	if !strings.Contains(model.badges(), "GAP") {
		t.Fatal("native gap did not reach compact badge")
	}
	model.resetLoss()
	if strings.Contains(model.badges(), "GAP") || model.resyncs != 3 {
		t.Fatal("session resync count leaked a gap into the next dataset")
	}
	model.bound = true
	model.Update(receivedMsg{stamp: model.stamp(), err: io.EOF})
	if !model.stale || !strings.Contains(model.badges(), "STALE") {
		t.Fatal("closed watch did not mark retained rows stale")
	}

	history := presentationModel(pane.Diagnostics, 1)
	history.metadata.Metadata.Partial = false
	history.history = make([]*v1.Batch, historyLimit)
	history.acceptHistory(&v1.Batch{})
	if !history.limited || !strings.Contains(history.badges(), "PARTIAL") {
		t.Fatal("bounded history did not expose partial coverage")
	}
}

func TestHistoryRefreshReplacesPriorRows(t *testing.T) {
	t.Parallel()
	model := presentationModel(pane.Diagnostics, 1)
	model.view = &boundedView{ctx: context.Background()}
	model.historyToken.InstanceID = "broker"
	model.historyToken.SourceGeneration = "diagnostics"
	for range 3 {
		model.history = nil
		model.historyBytes = 0
		for sequence := uint64(1); sequence <= 2; sequence++ {
			model.acceptHistory(&v1.Batch{
				InstanceId: "broker", SourceGeneration: "diagnostics", Sequence: sequence,
				Kind: v1.EventKind_PROGRESS, Metadata: &v1.Metadata{Source: "native"},
			})
		}
		if len(model.rows.items) != 2 || len(model.history) != 2 {
			t.Fatalf("history refresh retained prior reads: %d rows, %d batches",
				len(model.rows.items), len(model.history))
		}
	}
}

func presentationModel(destination pane.ID, active int) *Model {
	zero := float64(0)
	host := &v1.Host{
		Hostname: "node\x1b[2J", Os: "linux", Arch: "arm64", Kernel: "6.12", LogicalCpus: 2,
		MemoryTotalBytes: 16 << 30, MemoryAvailableBytes: 4 << 30,
		Load1: &zero, Load5: &zero, Load15: &zero,
		Cpus: []*v1.CPU{{Index: aggregateCPU, UserNs: 1, IdleNs: 2}, {Index: 0, UserNs: 1, IdleNs: 2}},
	}
	records := []*v1.Record{
		{Id: "host", Value: &v1.Record_Host{Host: host}},
		{Id: "mount", Value: &v1.Record_Filesystem{Filesystem: &v1.Filesystem{
			Mount: "/", Type: "xfs", TotalBytes: 1000, FreeBytes: 500, AvailableBytes: 400,
		}}},
		{Id: "disk", Value: &v1.Record_Disk{Disk: &v1.Disk{Name: "disk0", ReadBytes: 100, WriteBytes: 200}}},
		{Id: "interface", Value: &v1.Record_Interface{Interface: &v1.Interface{
			Name: "eth0", Up: true, Addresses: []string{"192.0.2.1/24"}, RxBytes: 100, TxBytes: 200,
		}}},
		{Id: "route", Value: &v1.Record_Route{Route: &v1.Route{Destination: "0.0.0.0/0", Gateway: "192.0.2.254"}}},
		{
			Id:    "neighbor",
			Value: &v1.Record_Neighbor{Neighbor: &v1.Neighbor{Address: "192.0.2.254", State: "REACHABLE"}},
		},
		{Id: "socket", Value: &v1.Record_Socket{Socket: &v1.Socket{
			Protocol: "tcp", LocalAddress: "127.0.0.1", LocalPort: 80, State: "LISTEN",
		}}},
		{
			Id:    "user",
			Value: &v1.Record_Identity{Identity: &v1.Identity{Name: "operator", UserId: "501", GroupId: "20"}},
		},
		{Id: "capability", Value: &v1.Record_Capability{Capability: &v1.Capability{}}},
		{
			Id:    "diagnostics",
			Value: &v1.Record_Diagnostics{Diagnostics: &v1.Diagnostics{Goroutines: 8, HeapBytes: 1024}},
		},
	}
	model := New(ui.NewTheme(true, true), destination)
	model.active = active
	model.metadata = &v1.Batch{
		Sequence: 1, SyncState: v1.SyncState_SYNCHRONIZED,
		Metadata: &v1.Metadata{Source: "native", Partial: true},
	}
	model.status = "Committed SYNCHRONIZED"
	model.resetTable()
	model.rebuild(records)
	if model.current().mode == schemaRows {
		base := observationRow{
			record: records[8], key: rowKey{probe: probeCapabilities, resource: "capability"}, mode: schemaRows,
		}
		model.rows.items = appendSchemaRows(nil, &base, payloadDescriptor(probeHostMetrics), "", 0)
		model.filter()
	}
	if model.current().mode == historyRows {
		model.rows.items = []observationRow{{
			batch: model.metadata, mode: historyRows, key: rowKey{probe: probeDiagnostics, resource: "1"},
		}}
		model.filter()
	}
	return model
}

func assertAllocation(t *testing.T, content string, width, height int) {
	t.Helper()
	if width <= 0 || height <= 0 {
		if content != "" {
			t.Fatalf("zero allocation rendered %q", content)
		}
		return
	}
	lines := strings.Split(content, "\n")
	if len(lines) != height {
		t.Fatalf("rendered %d rows; want %d:\n%s", len(lines), height, content)
	}
	for index, line := range lines {
		if cells := ansi.StringWidth(line); cells != width {
			t.Fatalf("row %d has %d cells; want %d: %q", index, cells, width, line)
		}
		if strings.Contains(line, "\x1b[2J") {
			t.Fatalf("untrusted terminal control reached row %d: %q", index, line)
		}
	}
}
