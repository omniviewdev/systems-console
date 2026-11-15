package processes_test

import (
	"reflect"
	"strconv"
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/panes/processes"
)

func processReference(pid uint32, start uint64) *v1.ProcessRef {
	return &v1.ProcessRef{HostId: "host", BootId: "boot", Namespace: "pid:[1]", Pid: pid, StartToken: start}
}

func processRecord(id string, pid uint32, start uint64, parent *v1.ProcessRef) *v1.Record {
	value := &v1.Process{Ref: processReference(pid, start), Parent: parent, Name: id, State: "S"}
	if parent != nil {
		value.ParentPid = parent.GetPid()
	}
	return &v1.Record{Id: id, Value: &v1.Record_Process{Process: value}}
}

func TestForestQualifiesZeroStartTokensAndMatchesParentsExactly(t *testing.T) {
	t.Parallel()
	parent := processRecord("zero-parent", 1, 0, nil)
	child := processRecord("zero-child", 2, 0, parent.GetProcess().GetRef())
	wrongLifetime := processRecord("different-parent-lifetime", 3, 0, processReference(1, 1))
	rows := processes.BuildForest([]*v1.Record{wrongLifetime, child, parent}).Rows("", nil, processes.SortOrder{})
	assertRowOrder(t, rows, "zero-parent", "zero-child", "different-parent-lifetime")
	if !rows[0].Qualified || !rows[1].Qualified || rows[1].Orphan ||
		rows[1].ParentKey != rows[0].Key || rows[1].Depth != 1 {
		t.Fatal("native zero-start parent and child lost their qualified lifetime edge")
	}
	if !rows[2].Qualified || !rows[2].Orphan || rows[2].ParentKey != "" {
		t.Fatal("nonzero parent token incorrectly matched the zero-start lifetime")
	}
	reused := processRecord("zero-parent", 1, 1, nil)
	replacement := processes.BuildForest([]*v1.Record{child, reused}).Rows("", nil, processes.SortOrder{})
	assertRowOrder(t, replacement, "zero-parent", "zero-child")
	if replacement[0].Key == rows[0].Key || replacement[1].Key != rows[1].Key ||
		!replacement[1].Orphan || replacement[1].ParentKey != "" {
		t.Fatal("a zero-start identity or its parent edge transferred to a new native lifetime")
	}
}

func TestForestDoesNotGuessParentFromPID(t *testing.T) {
	t.Parallel()
	parent := processRecord("replacement", 10, 200, nil)
	oldChild := processRecord("old-child", 20, 300, processReference(10, 100))
	unknownChild := processRecord("unverified-child", 30, 400, nil)
	unknownChild.GetProcess().ParentPid = 10
	verified := processRecord("verified-child", 40, 500, parent.GetProcess().GetRef())
	rows := processes.BuildForest([]*v1.Record{unknownChild, oldChild, verified, parent}).
		Rows("", nil, processes.SortOrder{})
	assertRowOrder(t, rows, "replacement", "verified-child", "old-child", "unverified-child")
	if rows[1].Depth != 1 || rows[1].ParentKey != rows[0].Key || rows[1].Orphan {
		t.Fatal("verified lifetime edge was not preserved")
	}
	for _, index := range []int{2, 3} {
		if !rows[index].Orphan || rows[index].Depth != 0 || rows[index].ParentKey != "" {
			t.Fatalf("unverified PID association became a parent edge: %+v", rows[index])
		}
	}
}

func TestForestCutsCyclesDeterministicallyAndKeepsEveryProcess(t *testing.T) {
	t.Parallel()
	first := processRecord("first", 10, 100, processReference(30, 300))
	second := processRecord("second", 20, 200, first.GetProcess().GetRef())
	third := processRecord("third", 30, 300, second.GetProcess().GetRef())
	self := processRecord("self", 40, 400, processReference(40, 400))
	orphan := processRecord("orphan", 50, 500, processReference(60, 600))
	inputs := [][]*v1.Record{
		{third, first, orphan, self, second},
		{self, second, first, third, orphan},
		{orphan, third, second, first, self},
	}
	var expected []processes.TreeRow
	for _, input := range inputs {
		forest := processes.BuildForest(input)
		rows := forest.Rows("", nil, processes.SortOrder{})
		assertRowOrder(t, rows, "first", "second", "third", "self", "orphan")
		if forest.Len() != len(input) || rows[0].Depth != 0 || rows[1].Depth != 1 || rows[2].Depth != 2 {
			t.Fatal("cycle cut lost a process or chose a non-deterministic root")
		}
		for _, row := range rows[:4] {
			if !row.Cycle {
				t.Fatalf("cycle participant %q was not marked", row.Record.GetId())
			}
		}
		if !rows[4].Orphan || rows[4].Cycle || rows[3].Depth != 0 {
			t.Fatal("orphan and self-cycle classification differ")
		}
		if expected != nil && !reflect.DeepEqual(expected, rows) {
			t.Fatal("input ordering changed the forest projection")
		}
		expected = rows
	}
}

func TestForestContextSearchRevealsAncestryWithoutChangingCollapse(t *testing.T) {
	t.Parallel()
	root := processRecord("root", 1, 100, nil)
	branch := processRecord("branch", 2, 200, root.GetProcess().GetRef())
	leaf := processRecord("needle", 3, 300, branch.GetProcess().GetRef())
	other := processRecord("other", 4, 400, root.GetProcess().GetRef())
	forest := processes.BuildForest([]*v1.Record{leaf, other, root, branch})
	all := forest.Rows("", nil, processes.SortOrder{})
	collapsed := map[string]bool{all[0].Key: true, all[1].Key: true}
	assertRowOrder(t, forest.Rows("", collapsed, processes.SortOrder{}), "root")
	filtered := forest.Rows("NeEdLe", collapsed, processes.SortOrder{})
	assertRowOrder(t, filtered, "root", "branch", "needle")
	if !filtered[0].Context || !filtered[1].Context || filtered[2].Context || filtered[2].Depth != 2 {
		t.Fatal("search dropped ancestry or marked a match as context")
	}
	assertRowOrder(t, forest.Rows("", collapsed, processes.SortOrder{}), "root")
	if rows := forest.Rows("not-present", collapsed, processes.SortOrder{}); len(rows) != 0 {
		t.Fatal("unrelated roots survived a nonmatching contextual search")
	}
}

func TestCollapseDoesNotTransferWhenRecordIDAndPIDAreReused(t *testing.T) {
	t.Parallel()
	old := processRecord("slot", 7, 100, nil)
	oldChild := processRecord("old-child", 8, 200, old.GetProcess().GetRef())
	oldRows := processes.BuildForest([]*v1.Record{old, oldChild}).Rows("", nil, processes.SortOrder{})
	collapsed := map[string]bool{oldRows[0].Key: true}
	fresh := processRecord("slot", 7, 900, nil)
	freshChild := processRecord("fresh-child", 9, 1000, fresh.GetProcess().GetRef())
	newRows := processes.BuildForest([]*v1.Record{freshChild, fresh}).Rows("", collapsed, processes.SortOrder{})
	assertRowOrder(t, newRows, "slot", "fresh-child")
	if oldRows[0].Key == newRows[0].Key || newRows[1].ParentKey != newRows[0].Key {
		t.Fatal("collapse or parent identity followed a reused PID/record ID into a different lifetime")
	}
}

func TestCommittedViewDeletionDoesNotReparentSurvivorToReusedPID(t *testing.T) {
	t.Parallel()
	parent := processRecord("parent-old", 10, 100, nil)
	child := processRecord("survivor", 11, 200, parent.GetProcess().GetRef())
	child.GetProcess().State = "Z"
	var view client.View
	applyBatch(t, &view, v1.EventKind_SNAPSHOT_START, 1)
	applyBatch(t, &view, v1.EventKind_SNAPSHOT, 1, child, parent)
	applyBatch(t, &view, v1.EventKind_SNAPSHOT_END, 1)
	records, _, _, _ := view.Snapshot()
	before := processes.BuildForest(records).Rows("", nil, processes.SortOrder{})
	childKey := before[1].Key
	applyBatch(t, &view, v1.EventKind_DELETE, 2, &v1.Record{Id: parent.GetId()})
	fresh := processRecord("parent-new", 10, 900, nil)
	applyBatch(t, &view, v1.EventKind_CREATE, 3, fresh)
	records, _, _, _ = view.Snapshot()
	after := processes.BuildForest(records).Rows("", nil, processes.SortOrder{})
	assertRowOrder(t, after, "parent-new", "survivor")
	if after[1].Key != childKey || !after[1].Orphan || after[1].ParentKey != "" || after[1].Depth != 0 {
		t.Fatal("committed deletion transferred a child to a different parent lifetime")
	}
	if after[1].Record.GetProcess().GetState() != "Z" {
		t.Fatal("an observed zombie process was hidden or its native state was fabricated")
	}
}

func TestForestDeepSearchUsesFiniteVerifiedAncestry(t *testing.T) {
	t.Parallel()
	const count = 4096
	records := make([]*v1.Record, 0, count)
	var parent *v1.ProcessRef
	for index := range count {
		pid := uint32(index + 1)
		record := processRecord("node-"+strconv.Itoa(index), pid, uint64(pid), parent)
		parent = record.GetProcess().GetRef()
		records = append(records, record)
	}
	forest := processes.BuildForest(records)
	root := forest.Rows("", nil, processes.SortOrder{})[0]
	rows := forest.Rows("node-4095", map[string]bool{root.Key: true}, processes.SortOrder{})
	if len(rows) != count || rows[count-1].Depth != count-1 || !rows[0].Context || rows[count-1].Context {
		t.Fatal("deep contextual search lost verified ancestors or failed to reveal a collapsed match")
	}
}

func applyBatch(t *testing.T, view *client.View, kind v1.EventKind, sequence uint64, records ...*v1.Record) {
	t.Helper()
	if err := view.Apply(&v1.Batch{
		InstanceId: "broker", SourceGeneration: "source", Sequence: sequence, Kind: kind,
		SyncState: v1.SyncState_SYNCHRONIZED, Records: records,
	}); err != nil {
		t.Fatalf("apply broker batch: %v", err)
	}
}

func assertRowOrder(t *testing.T, rows []processes.TreeRow, expected ...string) {
	t.Helper()
	actual := make([]string, len(rows))
	keys := make(map[string]struct{}, len(rows))
	for index := range rows {
		actual[index] = rows[index].Record.GetId()
		if _, duplicate := keys[rows[index].Key]; duplicate || rows[index].Key == "" {
			t.Fatal("forest emitted an empty or duplicate lifetime key")
		}
		keys[rows[index].Key] = struct{}{}
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("row order = %v, want %v", actual, expected)
	}
}
