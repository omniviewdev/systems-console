package processes_test

import (
	"math"
	"reflect"
	"slices"
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"google.golang.org/protobuf/proto"

	"github.com/omniviewdev/systems-console/internal/panes/processes"
)

func resourceRecord(id string, pid uint32, cpu *float64, memory *uint64) *v1.Record {
	record := processRecord(id, pid, uint64(pid)+100, nil)
	record.GetProcess().CpuCores, record.GetProcess().RssBytes = cpu, memory
	return record
}

func TestForestFlatResourcesSortGloballyWithUnknownsLast(t *testing.T) {
	t.Parallel()
	zero := resourceRecord("zero", 20, new(0.0), new(uint64(4096)))
	half := resourceRecord("half", 30, new(0.5), new(uint64(0)))
	wide := resourceRecord("multi-core", 40, new(4.25), new(uint64(2048)))
	first := resourceRecord("equal-old", 10, new(1.5), new(uint64(1024)))
	second := resourceRecord("equal-new", 10, new(1.5), new(uint64(1024)))
	second.GetProcess().GetRef().StartToken = 999
	wide.GetProcess().Parent = second.GetProcess().GetRef()
	wide.GetProcess().ParentPid = 10
	records := []*v1.Record{
		wide, second, half, zero, first,
		resourceRecord("overflow", 6, new(math.MaxFloat64), nil),
		resourceRecord("negative", 5, new(-0.25), nil),
		resourceRecord("negative-infinity", 4, new(math.Inf(-1)), nil),
		resourceRecord("positive-infinity", 3, new(math.Inf(1)), nil),
		resourceRecord("nan", 2, new(math.NaN()), nil),
		resourceRecord("absent", 1, nil, nil),
	}
	original := slices.Clone(records)
	copies := make([]*v1.Record, len(records))
	for index, record := range records {
		copies[index] = proto.Clone(record).(*v1.Record)
	}
	forest := processes.BuildForest(records)
	t.Cleanup(func() {
		for index, record := range records {
			if record != original[index] || !proto.Equal(record, copies[index]) {
				t.Fatal("building or sorting changed the caller's snapshot")
			}
		}
	})
	unknowns := []string{"absent", "nan", "positive-infinity", "negative-infinity", "negative", "overflow"}
	tests := []struct {
		name  string
		known []string
		order processes.SortOrder
	}{
		{
			name: "cpu-ascending", order: processes.SortOrder{Metric: processes.SortCPU, Flat: true},
			known: []string{"zero", "half", "equal-old", "equal-new", "multi-core"},
		},
		{
			name: "cpu-descending", order: processes.SortOrder{Metric: processes.SortCPU, Descending: true, Flat: true},
			known: []string{"multi-core", "equal-old", "equal-new", "half", "zero"},
		},
		{
			name: "memory-ascending", order: processes.SortOrder{Metric: processes.SortMemory, Flat: true},
			known: []string{"half", "equal-old", "equal-new", "multi-core", "zero"},
		},
		{
			name:  "memory-descending",
			order: processes.SortOrder{Metric: processes.SortMemory, Descending: true, Flat: true},
			known: []string{"zero", "multi-core", "equal-old", "equal-new", "half"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			rows := forest.Rows("", map[string]bool{"unused": true}, test.order)
			assertRowOrder(t, rows, append(slices.Clone(test.known), unknowns...)...)
			assertFlatRows(t, rows)
		})
	}
}

func TestForestFlatNameAndPIDSortAcrossParentAndHostBoundaries(t *testing.T) {
	t.Parallel()
	zulu := resourceRecord("Zulu", 1, nil, nil)
	zulu.GetProcess().GetRef().HostId = "z-host"
	beta := resourceRecord("beta", 2, nil, nil)
	upper := resourceRecord("ALPHA", 99, nil, nil)
	lower := resourceRecord("alpha", 3, nil, nil)
	child := resourceRecord("aardvark", 4, nil, nil)
	child.GetProcess().Parent, child.GetProcess().ParentPid = zulu.GetProcess().GetRef(), 1
	forest := processes.BuildForest([]*v1.Record{upper, zulu, lower, child, beta})
	tests := []struct {
		name  string
		want  []string
		order processes.SortOrder
	}{
		{
			name: "name-ascending", order: processes.SortOrder{Metric: processes.SortName, Flat: true},
			want: []string{"aardvark", "alpha", "ALPHA", "beta", "Zulu"},
		},
		{
			name:  "name-descending",
			order: processes.SortOrder{Metric: processes.SortName, Descending: true, Flat: true},
			want:  []string{"Zulu", "beta", "alpha", "ALPHA", "aardvark"},
		},
		{
			name: "pid-ascending", order: processes.SortOrder{Metric: processes.SortPID, Flat: true},
			want: []string{"Zulu", "beta", "alpha", "aardvark", "ALPHA"},
		},
		{
			name: "pid-descending", order: processes.SortOrder{Metric: processes.SortPID, Descending: true, Flat: true},
			want: []string{"ALPHA", "aardvark", "alpha", "beta", "Zulu"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			rows := forest.Rows("", nil, test.order)
			assertRowOrder(t, rows, test.want...)
			assertFlatRows(t, rows)
		})
	}
}

func TestForestResourceTiesUseFullLifetimeAndRecordIdentity(t *testing.T) {
	t.Parallel()
	old := processRecord("z-old", 7, 100, nil)
	fresh := processRecord("a-fresh", 7, 900, nil)
	duplicateRef := processRecord("z-fresh", 7, 900, nil)
	otherHost := processRecord("low-pid-other-host", 1, 1, nil)
	otherHost.GetProcess().GetRef().HostId = "z-host"
	records := []*v1.Record{otherHost, duplicateRef, fresh, old}
	for _, record := range records {
		process := record.GetProcess()
		process.Name, process.CpuCores, process.RssBytes = "worker", new(1.5), new(uint64(1024))
	}
	want := []string{"z-old", "a-fresh", "z-fresh", "low-pid-other-host"}
	reversed := slices.Clone(records)
	slices.Reverse(reversed)
	forests := []*processes.Forest{processes.BuildForest(records), processes.BuildForest(reversed)}
	for _, metric := range []processes.SortMetric{processes.SortCPU, processes.SortMemory, processes.SortName} {
		for _, descending := range []bool{false, true} {
			for _, flat := range []bool{false, true} {
				order := processes.SortOrder{Metric: metric, Descending: descending, Flat: flat}
				for _, forest := range forests {
					assertRowOrder(t, forest.Rows("", nil, order), want...)
				}
			}
		}
	}
}

func TestForestCPUOrderingUsesUnroundedOwnRates(t *testing.T) {
	t.Parallel()
	low := resourceRecord("lower-rate", 90, new(0.250001), nil)
	high := resourceRecord("higher-rate", 1, new(0.250002), nil)
	forest := processes.BuildForest([]*v1.Record{low, high})
	for _, flat := range []bool{false, true} {
		ascending := processes.SortOrder{Metric: processes.SortCPU, Flat: flat}
		assertRowOrder(t, forest.Rows("", nil, ascending), "lower-rate", "higher-rate")
		ascending.Descending = true
		assertRowOrder(t, forest.Rows("", nil, ascending), "higher-rate", "lower-rate")
	}
}

func TestForestTreeSortsRootsAndSiblingsWithoutSubtreeSums(t *testing.T) {
	t.Parallel()
	root := resourceRecord("z-root", 10, new(0.25), new(uint64(100)))
	low := resourceRecord("a-low", 11, new(0.5), new(uint64(200)))
	hot := resourceRecord("z-hot", 12, new(8.0), new(uint64(10)))
	grandchild := resourceRecord("needle-grandchild", 13, new(100.0), new(uint64(1)))
	other := resourceRecord("a-root", 20, new(2.0), new(uint64(20)))
	otherChild := resourceRecord("middle", 21, new(1.0), new(uint64(300)))
	orphan := resourceRecord("needle-orphan", 30, new(3.0), new(uint64(400)))
	low.GetProcess().Parent, hot.GetProcess().Parent = root.GetProcess().GetRef(), root.GetProcess().GetRef()
	grandchild.GetProcess().Parent = low.GetProcess().GetRef()
	otherChild.GetProcess().Parent = other.GetProcess().GetRef()
	orphan.GetProcess().Parent = processReference(10, 99)
	forest := processes.BuildForest([]*v1.Record{grandchild, hot, otherChild, root, orphan, low, other})
	baseline := forest.Rows("", nil, processes.SortOrder{})
	tests := []struct {
		name  string
		want  []string
		order processes.SortOrder
	}{
		{
			name: "cpu-ascending", order: processes.SortOrder{Metric: processes.SortCPU},
			want: []string{"z-root", "a-low", "needle-grandchild", "z-hot", "a-root", "middle", "needle-orphan"},
		},
		{
			name: "cpu-descending", order: processes.SortOrder{Metric: processes.SortCPU, Descending: true},
			want: []string{"needle-orphan", "a-root", "middle", "z-root", "z-hot", "a-low", "needle-grandchild"},
		},
		{
			name: "memory-ascending", order: processes.SortOrder{Metric: processes.SortMemory},
			want: []string{"a-root", "middle", "z-root", "z-hot", "a-low", "needle-grandchild", "needle-orphan"},
		},
		{
			name: "memory-descending", order: processes.SortOrder{Metric: processes.SortMemory, Descending: true},
			want: []string{"needle-orphan", "z-root", "a-low", "needle-grandchild", "z-hot", "a-root", "middle"},
		},
		{
			name: "name-ascending", order: processes.SortOrder{Metric: processes.SortName},
			want: []string{"a-root", "middle", "needle-orphan", "z-root", "a-low", "needle-grandchild", "z-hot"},
		},
		{
			name: "name-descending", order: processes.SortOrder{Metric: processes.SortName, Descending: true},
			want: []string{"z-root", "z-hot", "a-low", "needle-grandchild", "needle-orphan", "a-root", "middle"},
		},
		{
			name: "pid-descending", order: processes.SortOrder{Metric: processes.SortPID, Descending: true},
			want: []string{"needle-orphan", "a-root", "middle", "z-root", "z-hot", "a-low", "needle-grandchild"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			rows := forest.Rows("", nil, test.order)
			assertRowOrder(t, rows, test.want...)
			assertTreeIdentities(t, rows, baseline)
		})
	}
	collapsed := map[string]bool{baseline[0].Key: true, baseline[1].Key: true}
	cpu := processes.SortOrder{Metric: processes.SortCPU, Descending: true}
	assertRowOrder(t, forest.Rows("", collapsed, cpu), "needle-orphan", "a-root", "middle", "z-root")
	filtered := forest.Rows(" NeEdLe ", collapsed, cpu)
	assertRowOrder(t, filtered, "needle-orphan", "z-root", "a-low", "needle-grandchild")
	if !filtered[0].Orphan || filtered[0].Context || filtered[0].ParentKey != "" ||
		!filtered[1].Context || !filtered[2].Context || filtered[3].Context || filtered[3].Depth != 2 {
		t.Fatal("sorted search changed verified ancestry, orphan status, or context classification")
	}
	cpu.Flat = true
	assertFlatRows(t, forest.Rows("", collapsed, cpu))
	flat := forest.Rows("needle", collapsed, cpu)
	assertRowOrder(t, flat, "needle-grandchild", "needle-orphan")
	assertFlatRows(t, flat)
	if len(collapsed) != 2 || !collapsed[baseline[0].Key] || !collapsed[baseline[1].Key] {
		t.Fatal("flat sorting or contextual search changed collapse state")
	}
	if !reflect.DeepEqual(baseline, forest.Rows("", nil, processes.SortOrder{})) {
		t.Fatal("sorting changed baseline adjacency or traversal")
	}
}

func TestForestSortingPreservesCycleOrphanAndQualificationFlags(t *testing.T) {
	t.Parallel()
	first := resourceRecord("first", 1, new(1.0), new(uint64(100)))
	second := resourceRecord("second", 2, new(2.0), new(uint64(200)))
	first.GetProcess().Parent, second.GetProcess().Parent = second.GetProcess().GetRef(), first.GetProcess().GetRef()
	orphan := resourceRecord("orphan", 3, nil, nil)
	orphan.GetProcess().Parent = processReference(99, 99)
	unqualified := resourceRecord("unqualified", 0, nil, nil)
	forest := processes.BuildForest([]*v1.Record{second, orphan, first, unqualified})
	baseline := forest.Rows("", nil, processes.SortOrder{})
	for _, metric := range []processes.SortMetric{processes.SortPID, processes.SortCPU, processes.SortMemory, processes.SortName} {
		for _, descending := range []bool{false, true} {
			order := processes.SortOrder{Metric: metric, Descending: descending}
			assertTreeIdentities(t, forest.Rows("", nil, order), baseline)
			order.Flat = true
			rows := forest.Rows("", nil, order)
			assertFlatRows(t, rows)
			for _, row := range rows {
				original := findRow(t, baseline, row.Record.GetId())
				if row.Key != original.Key || row.Orphan != original.Orphan ||
					row.Cycle != original.Cycle || row.Qualified != original.Qualified {
					t.Fatal("flat resource ordering changed lifetime identity flags")
				}
			}
		}
	}
}

func TestForestResourceSortingDoesNotTransferCollapseToReusedPID(t *testing.T) {
	t.Parallel()
	old := resourceRecord("slot", 7, new(0.1), nil)
	child := resourceRecord("survivor", 8, new(8.0), nil)
	child.GetProcess().Parent = old.GetProcess().GetRef()
	cpu := processes.SortOrder{Metric: processes.SortCPU, Descending: true, Flat: true}
	before := processes.BuildForest([]*v1.Record{old, child}).Rows("", nil, cpu)
	assertRowOrder(t, before, "survivor", "slot")
	oldRoot, oldChild := findRow(t, before, "slot"), findRow(t, before, "survivor")
	collapsed := map[string]bool{oldRoot.Key: true}
	fresh := resourceRecord("slot", 7, new(4.0), nil)
	fresh.GetProcess().GetRef().StartToken = 900
	freshChild := resourceRecord("fresh-child", 9, new(1.0), nil)
	freshChild.GetProcess().Parent = fresh.GetProcess().GetRef()
	forest := processes.BuildForest([]*v1.Record{freshChild, child, fresh})
	cpu.Flat = false
	after := forest.Rows("", collapsed, cpu)
	assertRowOrder(t, after, "survivor", "slot", "fresh-child")
	newRoot, survivor := findRow(t, after, "slot"), findRow(t, after, "survivor")
	if oldRoot.Key == newRoot.Key || oldChild.Key != survivor.Key || !survivor.Orphan || survivor.ParentKey != "" ||
		findRow(t, after, "fresh-child").ParentKey != newRoot.Key {
		t.Fatal("resource ordering followed a PID or record ID into a different native lifetime")
	}
}

func assertFlatRows(t *testing.T, rows []processes.TreeRow) {
	t.Helper()
	for _, row := range rows {
		if !row.Flat || row.Depth != 0 || row.Context || row.HasChildren || row.ParentKey != "" {
			t.Fatalf("flat row retained hierarchy or ancestor context: %+v", row)
		}
	}
}

func assertTreeIdentities(t *testing.T, rows, baseline []processes.TreeRow) {
	t.Helper()
	if len(rows) != len(baseline) {
		t.Fatal("resource ordering dropped a process lifetime")
	}
	for _, row := range rows {
		original := findRow(t, baseline, row.Record.GetId())
		if row.Flat || row.Key != original.Key || row.ParentKey != original.ParentKey || row.Depth != original.Depth ||
			row.HasChildren != original.HasChildren || row.Orphan != original.Orphan || row.Cycle != original.Cycle ||
			row.Qualified != original.Qualified || row.Context != original.Context {
			t.Fatalf("resource ordering changed verified identity or ancestry for %q", row.Record.GetId())
		}
	}
}

func findRow(t *testing.T, rows []processes.TreeRow, id string) processes.TreeRow {
	t.Helper()
	for _, row := range rows {
		if row.Record.GetId() == id {
			return row
		}
	}
	t.Fatalf("missing process record %q", id)
	return processes.TreeRow{}
}

func TestForestTreeResourcesKeepUnknownRootsAndSiblingsLast(t *testing.T) {
	t.Parallel()
	root := resourceRecord("known-root", 20, new(1.0), new(uint64(1)))
	zeroRoot := resourceRecord("zero-root", 30, new(0.0), new(uint64(0)))
	highChild := resourceRecord("high-child", 40, new(2.0), new(uint64(2)))
	zeroChild := resourceRecord("zero-child", 50, new(0.0), new(uint64(0)))
	absentChild := resourceRecord("absent-child", 5, nil, nil)
	nanChild := resourceRecord("nan-child", 6, new(math.NaN()), nil)
	negativeChild := resourceRecord("negative-child", 7, new(-1.0), nil)
	for _, child := range []*v1.Record{highChild, zeroChild, absentChild, nanChild, negativeChild} {
		child.GetProcess().Parent = root.GetProcess().GetRef()
	}
	absentRoot := resourceRecord("absent-root", 1, nil, nil)
	infiniteRoot := resourceRecord("infinite-root", 2, new(math.Inf(1)), nil)
	hotDescendant := resourceRecord("hot-descendant", 60, new(100.0), new(uint64(100)))
	hotDescendant.GetProcess().Parent = absentRoot.GetProcess().GetRef()
	forest := processes.BuildForest([]*v1.Record{
		nanChild,
		root,
		highChild,
		absentRoot,
		zeroChild,
		infiniteRoot,
		zeroRoot,
		absentChild,
		negativeChild,
		hotDescendant,
	})
	for _, metric := range []processes.SortMetric{processes.SortCPU, processes.SortMemory} {
		ascending := processes.SortOrder{Metric: metric}
		assertRowOrder(t, forest.Rows("", nil, ascending),
			"zero-root", "known-root", "zero-child", "high-child", "absent-child", "nan-child", "negative-child",
			"absent-root", "hot-descendant", "infinite-root")
		ascending.Descending = true
		assertRowOrder(t, forest.Rows("", nil, ascending),
			"known-root", "high-child", "zero-child", "absent-child", "nan-child", "negative-child",
			"zero-root", "absent-root", "hot-descendant", "infinite-root")
	}
}
