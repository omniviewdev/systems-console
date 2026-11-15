package processes

import (
	"math"
	"strings"
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestSortedRowsShowCPUPercentAndNativeRSSBytes(t *testing.T) {
	t.Parallel()
	record := &v1.Record{Id: "worker", Value: &v1.Record_Process{Process: &v1.Process{
		Ref:  &v1.ProcessRef{HostId: "host", BootId: "boot", Namespace: "pid:[1]", Pid: 7, StartToken: 1},
		Name: "worker", State: "R", CpuCores: new(4.25), RssBytes: new(uint64(2048)),
	}}}
	forest := BuildForest([]*v1.Record{record})
	for _, columns := range []int{compactColumns, processColumns} {
		rows := processRows{items: forest.Rows("", nil, SortOrder{Metric: SortCPU, Flat: true}), columns: columns}
		cells := make([]string, columns)
		rows.Cells(0, cells)
		cpuIndex := columns - 2
		if strings.TrimSpace(cells[cpuIndex]) != "425.0%" || strings.TrimSpace(cells[cpuIndex+1]) != "2.0 KiB" {
			t.Fatalf("native multi-core CPU/RSS cells = %q", cells)
		}
		table := newProcessTable(columns)
		table.Resize(120, 5)
		view := table.View(ui.NewTheme(false, true), &rows)
		if !strings.Contains(view, "CPU%") || strings.Contains(view, "CPU/core") || !strings.Contains(view, "RSS") {
			t.Fatalf("resource headings misstate CPU/RSS units: %q", view)
		}
	}
}

func TestFlatRowsHaveNoIndentFoldOrForcedAncestorMarker(t *testing.T) {
	t.Parallel()
	parentRef := &v1.ProcessRef{HostId: "host", BootId: "boot", Namespace: "pid:[1]", Pid: 1, StartToken: 1}
	parent := &v1.Record{Id: "parent", Value: &v1.Record_Process{Process: &v1.Process{Ref: parentRef, Name: "parent"}}}
	child := &v1.Record{Id: "child", Value: &v1.Record_Process{Process: &v1.Process{
		Ref:    &v1.ProcessRef{HostId: "host", BootId: "boot", Namespace: "pid:[1]", Pid: 2, StartToken: 2},
		Parent: parentRef, Name: "needle", CpuCores: new(2.5),
	}}}
	forest := BuildForest([]*v1.Record{child, parent})
	tree := forest.Rows("", nil, SortOrder{})
	collapsed := map[string]bool{tree[0].Key: true}
	rows := processRows{
		items:     forest.Rows("needle", collapsed, SortOrder{Metric: SortCPU, Flat: true}),
		collapsed: collapsed, filtered: true, columns: compactColumns,
	}
	if rows.Len() != 1 {
		t.Fatal("flat filter included a nonmatching ancestor")
	}
	cells := make([]string, compactColumns)
	rows.Cells(0, cells)
	if cells[1] != "needle" {
		t.Fatalf("flat name retained indent, fold, or ancestor marker: %q", cells[1])
	}
	if strings.TrimSpace(cells[2]) != "250.0%" || strings.TrimSpace(cells[3]) != "—" {
		t.Fatal("flat row fabricated a resource value or changed per-core CPU semantics")
	}
	rows.items = forest.Rows("", collapsed, SortOrder{Metric: SortCPU, Flat: true})
	for index, row := range rows.items {
		rows.Cells(index, cells)
		if cells[1] != row.Record.GetProcess().GetName() {
			t.Fatalf("flat parent retained a fold marker: %q", cells[1])
		}
	}
	rows.items, rows.filtered = tree, false
	rows.Cells(0, cells)
	if cells[1] != "▸ parent" {
		t.Fatalf("flat rendering changed tree collapse marker: %q", cells[1])
	}
}

func TestResourceSortingAndCPUTextAgreeOnUnavailableValues(t *testing.T) {
	t.Parallel()
	for _, value := range []*float64{nil, new(math.NaN()), new(math.Inf(1)), new(math.Inf(-1)), new(-0.01), new(math.MaxFloat64)} {
		process := &v1.Process{CpuCores: value}
		key := newProcessSortKey(process)
		if key.cpuKnown || cpuText(process) != "—" {
			t.Fatal("unavailable CPU was sortable as known or displayed as a measurement")
		}
	}
	for _, value := range []float64{0, 0.25, 1, 4.25} {
		process := &v1.Process{CpuCores: new(value)}
		if !newProcessSortKey(process).cpuKnown || cpuText(process) == "—" {
			t.Fatal("valid per-core CPU was treated as unavailable")
		}
	}
}
