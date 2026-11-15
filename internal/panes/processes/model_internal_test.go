package processes

import (
	"context"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestNewSessionResetClearsPriorOutcomeAndRejectsLateHostMessage(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		status string
	}{
		{
			name:   "native-accepted",
			status: "Native signal accepted: TERM 41/0 on host A; process exit unverified",
		},
		{
			name:   "unknown-outcome",
			status: "Outcome UNKNOWN; no automatic retry: TERM 41/0 on host A",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			const (
				hostAEpoch = 101
				hostBEpoch = 202
			)
			model := New(ui.NewTheme(false, true))
			model.Resize(120, 30)
			model.active, model.sessionEpoch, model.viewEpoch = true, hostAEpoch, 1
			stampA := model.nextStamp()
			model.actionStamp = stampA
			fromA := signalMsg{stamp: stampA, status: test.status}
			model.Update(fromA)
			if !strings.Contains(model.View().Content, test.status) {
				t.Fatal("active host A's native outcome was not presented")
			}

			model.Close()
			model.sessionEpoch = hostBEpoch
			model.resetData()
			model.active = true
			if strings.Contains(model.View().Content, test.status) {
				t.Fatal("host A's signal outcome was presented under the new host B session")
			}
			model.Update(fromA)
			if strings.Contains(model.View().Content, test.status) {
				t.Fatal("late host A outcome repopulated the new session after reset")
			}

			const statusB = "Native signal accepted: TERM 52/9 on host B; process exit unverified"
			stampB := model.nextStamp()
			model.actionStamp = stampB
			model.Update(signalMsg{stamp: stampB, status: statusB})
			model.Update(fromA)
			content := model.View().Content
			if !strings.Contains(content, statusB) || strings.Contains(content, test.status) {
				t.Fatal("late host A result replaced host B's current native outcome")
			}
		})
	}
}

func TestOptionalProcessMetricsDistinguishUnknownAndMeasuredZero(t *testing.T) {
	t.Parallel()
	zero, resident := uint64(0), uint64(4096)
	cases := []struct {
		read        *uint64
		write       *uint64
		rss         *uint64
		virtual     *uint64
		name        string
		wantRead    string
		wantWrite   string
		wantRSS     string
		wantVirtual string
	}{
		{name: "unknown", wantRead: "—", wantWrite: "—", wantRSS: "—", wantVirtual: "—"},
		{
			name: "measured-zero", read: &zero, write: &zero, rss: &zero, virtual: &zero,
			wantRead: "0 B", wantWrite: "0 B", wantRSS: "0 B", wantVirtual: "0 B",
		},
		{
			name: "independent-presence", read: &zero, rss: &resident,
			wantRead: "0 B", wantWrite: "—", wantRSS: "4.0 KiB", wantVirtual: "—",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			process := &v1.Process{
				Ref:       &v1.ProcessRef{HostId: "host", BootId: "boot", Namespace: "pid:[1]", Pid: 1},
				ReadBytes: test.read, WriteBytes: test.write, RssBytes: test.rss, VirtualBytes: test.virtual,
			}
			record := &v1.Record{Id: "native-metrics", Value: &v1.Record_Process{Process: process}}
			model := New(ui.NewTheme(false, true))
			model.installForest([]*v1.Record{record})
			cells := make([]string, processColumns)
			model.rows.Cells(0, cells)
			if got := strings.TrimSpace(cells[4]); got != test.wantRSS {
				t.Fatalf("RSS cell = %q, want %q", got, test.wantRSS)
			}
			model.detailLines = detailPreview(process, nil)
			model.detailsOpen = true
			model.diagnostics = true
			model.Resize(120, 30)
			content := strings.Join(model.detailView(), "\n")
			if !strings.Contains(content, "Cumulative I/O: read="+test.wantRead+" write="+test.wantWrite) ||
				!strings.Contains(content, "Virtual="+test.wantVirtual+" • threads=") {
				t.Fatalf("optional metric presence changed in selected detail:\n%s", content)
			}
		})
	}
}

func TestProcessPaneFillsAllocatedBounds(t *testing.T) {
	t.Parallel()
	sizes := [][2]int{{80, 21}, {120, 37}, {78, 21}, {118, 37}, {60, 14}, {44, 10}, {24, 6}, {12, 3}, {2, 2}, {1, 1}}
	for _, size := range sizes {
		for _, mode := range []string{"table", "detail", "confirmation"} {
			t.Run(strconv.Itoa(size[0])+"x"+strconv.Itoa(size[1])+"/"+mode, func(t *testing.T) {
				t.Parallel()
				model := processPaneModeFixture(mode)
				model.Resize(size[0], size[1])
				assertProcessPaneBounds(t, model.View().Content, size)
			})
		}
	}
}

func processPaneModeFixture(mode string) *Model {
	model := processPaneFixture(64)
	model.table.SetIndex(52, &model.rows)
	switch mode {
	case "detail":
		model.detailsOpen = true
		model.detailLines = []string{"Executable: " + strings.Repeat("界/", 100)}
	case "confirmation":
		row := model.selectedRow()
		model.confirmation = &signalConfirmation{
			reference: copyReference(row.Record.GetProcess().GetRef()),
			label:     "TERM", phrase: "TERM 53/0", name: safeFact(row.Record.GetProcess().GetName()),
		}
	}
	return model
}

func assertProcessPaneBounds(t *testing.T, content string, size [2]int) {
	t.Helper()
	lines := strings.Split(content, "\n")
	if len(lines) != size[1] {
		t.Fatalf("height = %d, want %d", len(lines), size[1])
	}
	for index, line := range lines {
		if width := ansi.StringWidth(line); width != size[0] {
			t.Fatalf("line %d width = %d, want %d: %q", index, width, size[0], line)
		}
	}
	if strings.Contains(content, "\x1b[31m") {
		t.Fatal("remote process name injected terminal styling")
	}
}

func TestProcessLayoutPreservesSelectedLifetime(t *testing.T) {
	t.Parallel()
	model := processPaneFixture(64)
	model.Resize(80, 21)
	model.table.SetIndex(52, &model.rows)
	selected := model.table.Selected()
	for _, size := range [][2]int{{120, 37}, {44, 10}, {80, 21}, {24, 6}, {118, 37}} {
		for _, detail := range []bool{true, false} {
			model.detailsOpen = detail
			model.Resize(size[0], size[1])
			if model.table.Selected() != selected || model.table.Index() != 52 {
				t.Fatal("layout transferred selection to another process lifetime")
			}
		}
	}
}

func TestInspectorScrollStopsAtVisibleBoundary(t *testing.T) {
	t.Parallel()
	model := processPaneFixture(1)
	model.detailsOpen = true
	model.diagnostics = true
	model.detailLines = []string{"Executable: " + strings.Repeat("long/path/", 100)}
	model.Resize(80, 21)
	for range 1000 {
		model.scrollDetail(1)
	}
	end := max(0, len(model.inspectorLines())-model.detailHeight)
	if model.detailOffset != end || end == 0 {
		t.Fatalf("inspector offset = %d, want final visible page %d", model.detailOffset, end)
	}
	model.scrollDetail(1)
	if model.detailOffset != end {
		t.Fatal("inspector scrolled beyond final visible page")
	}
	model.scrollDetail(-1)
	if model.detailOffset != end-1 {
		t.Fatal("inspector failed to scroll back from final page")
	}
}

func TestTotalProcessCountRequiresCompleteCommittedEnumeration(t *testing.T) {
	t.Parallel()
	tests := []struct {
		complete *bool
		name     string
		count    int
		partial  bool
		loading  bool
		gap      bool
		unseen   bool
		known    bool
	}{
		{name: "complete", count: 3, complete: new(true), known: true},
		{name: "complete-empty", complete: new(true), known: true},
		{name: "field-caveat", count: 3, complete: new(true), partial: true, known: true},
		{name: "unknown-membership", count: 3},
		{name: "incomplete", count: 3, complete: new(false)},
		{name: "loading", count: 3, complete: new(true), loading: true},
		{name: "gap", count: 3, complete: new(true), gap: true},
		{name: "uncommitted", count: 3, complete: new(true), unseen: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model := processPaneFixture(test.count)
			model.metadata = &v1.Metadata{EnumerationComplete: test.complete, Partial: test.partial}
			model.loading, model.continuous, model.committed = test.loading, !test.gap, !test.unseen
			count, known := model.totalProcesses()
			if count != test.count || known != test.known {
				t.Fatalf("total = (%d, %t), want (%d, %t)", count, known, test.count, test.known)
			}
			if test.count != 0 {
				model.search.SetValue("no matching native process")
				model.projectRows("")
				filteredCount, filteredKnown := model.totalProcesses()
				if model.rows.Len() != 0 || filteredCount != count || filteredKnown != known {
					t.Fatal("context filter changed total process count")
				}
			}
		})
	}
}

func TestOptionalCPUDoesNotInventZero(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		value *float64
		want  string
	}{
		{name: "unknown", want: "—"},
		{name: "zero", value: new(0.0), want: "0.0%"},
		{name: "multiple-cores", value: new(1.5), want: "150.0%"},
		{name: "negative", value: new(-1.0), want: "—"},
		{name: "invalid", value: new(math.NaN()), want: "—"},
		{name: "infinite", value: new(math.Inf(1)), want: "—"},
		{name: "overflow", value: new(math.MaxFloat64), want: "—"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := cpuText(&v1.Process{CpuCores: test.value}); got != test.want {
				t.Fatalf("CPU = %q, want %q", got, test.want)
			}
		})
	}
}

func TestSignalConfirmationRetainsZeroTokenAndBlocksHiddenPrompt(t *testing.T) {
	t.Parallel()
	model := processPaneFixture(1)
	model.profileControl, model.nativeControl = true, true
	model.viewContext = context.Background()
	model.Resize(80, 21)
	model.confirmSignal(signalTerminate, "TERM")
	if model.confirmation == nil || model.confirmation.reference.GetStartToken() != 0 ||
		model.confirmation.phrase != "TERM 1/0" {
		t.Fatal("signal confirmation dropped valid zero start token")
	}
	model.confirmInput.SetValue(model.confirmation.phrase)
	model.Resize(40, 8)
	if command := model.submitSignal(); command != nil || model.actionPending || model.confirmation != nil {
		t.Fatal("signal submission proceeded after confirmation became too small to display")
	}
}

func processPaneFixture(count int) *Model {
	model := New(ui.NewTheme(false, true))
	model.active, model.committed, model.continuous = true, true, true
	model.metadata = &v1.Metadata{EnumerationComplete: new(true)}
	model.watchStatus = ""
	records := make([]*v1.Record, count)
	var parent *v1.ProcessRef
	for index := range records {
		reference := &v1.ProcessRef{
			HostId: "host", BootId: "boot", Namespace: "pid:[1]", Pid: uint32(index + 1),
		}
		process := &v1.Process{
			Ref: reference, Parent: parent, Name: "worker界\x1b[31m\t" + strconv.Itoa(index),
			State: "S", UserId: "501", CpuCores: new(0.25), RssBytes: new(uint64(4096)),
		}
		records[index] = &v1.Record{Id: strconv.Itoa(index), Value: &v1.Record_Process{Process: process}}
		parent = reference
	}
	model.installForest(records)
	return model
}
