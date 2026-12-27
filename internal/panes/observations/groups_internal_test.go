package observations

import (
	"strings"
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	statusOK       = v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_OK
	statusDisabled = v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_CONTROLLER_DISABLED
	statusDenied   = v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_PERMISSION_DENIED
	statusMissing  = v1.ResourceGroupFieldStatus_RESOURCE_GROUP_FIELD_STATUS_MISSING
)

// Unlimited, disabled, denied, missing, and a measured zero must all read differently.
func TestGroupLimitsKeepEveryStateDistinct(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"unlimited": limitText(&v1.ResourceGroupLimit{Status: statusOK, Unlimited: true}, true),
		"disabled":  limitText(&v1.ResourceGroupLimit{Status: statusDisabled}, true),
		"denied":    limitText(&v1.ResourceGroupLimit{Status: statusDenied}, true),
		"missing":   limitText(&v1.ResourceGroupLimit{Status: statusMissing}, true),
		"zero":      limitText(&v1.ResourceGroupLimit{Status: statusOK, Value: new(uint64)}, true),
	}
	seen := map[string]string{}
	for name, text := range cases {
		if other, dup := seen[text]; dup {
			t.Errorf("%s and %s both render as %q", name, other, text)
		}
		seen[text] = name
	}
	if !strings.Contains(cases["unlimited"], "unlimited") || strings.Contains(cases["denied"], "0") {
		t.Errorf("limit texts = %v", cases)
	}
	if got := groupBytes(statusDenied, false, 0); got != "denied" {
		t.Errorf("denied bytes = %q", got)
	}
	if got := groupBytes(statusOK, false, 0); got != absentText {
		t.Errorf("ok but absent bytes = %q", got)
	}
}

const second = uint64(1_000_000_000)

// groupRead is one group's read ending at end, with the window a real read has.
func groupRead(id, usage, end uint64) *v1.ResourceGroup {
	start := end - second/1000
	return &v1.ResourceGroup{
		Ref:                  &v1.ResourceGroupRef{ObjectId: id, HostId: "h", BootId: "b", Namespace: "ns"},
		Cpu:                  &v1.ResourceGroupCPU{StatStatus: statusOK, UsageUsec: &usage},
		ReadStartMonotonicNs: &start, ReadEndMonotonicNs: &end,
	}
}

func records(groups ...*v1.ResourceGroup) []*v1.Record {
	out := make([]*v1.Record, 0, len(groups))
	for _, group := range groups {
		out = append(out, &v1.Record{Id: "g", Value: &v1.Record_ResourceGroup{ResourceGroup: group}})
	}
	return out
}

func collection(start uint64) *v1.Batch {
	return &v1.Batch{InstanceId: "i", IntervalMs: 1000, CollectionStartMonotonicNs: start}
}

func TestGroupCPURateNeedsTwoReadsOfTheSameLifetime(t *testing.T) {
	t.Parallel()
	model := New(nil, 0)
	model.updateGroupCPU(records(groupRead(7, 1_000_000, 10*second)), collection(10*second-second/2))
	if _, known := model.groups.cores[7]; known {
		t.Fatal("first read produced a rate")
	}
	// 0.5 s of CPU over 1 s of window is half a core.
	model.updateGroupCPU(records(groupRead(7, 1_500_000, 11*second)), collection(11*second-second/2))
	if got := model.groups.cores[7]; got < 0.49 || got > 0.51 {
		t.Fatalf("cores = %v", got)
	}
	// A replaced group is a new lifetime, and a counter that went backwards has no rate.
	model.updateGroupCPU(records(groupRead(8, 9_000_000, 12*second)), collection(12*second-second/2))
	model.updateGroupCPU(records(groupRead(8, 100, 13*second)), collection(13*second-second/2))
	if _, known := model.groups.cores[8]; known {
		t.Fatalf("cores = %v, want no rate for a new lifetime or a reset counter", model.groups.cores)
	}
}

// A watch resends only changed groups. A group left out by two whole later collections is idle: 0.00, not "sampling ?".
func TestGroupNotResentAfterWholeCollectionsIsIdle(t *testing.T) {
	t.Parallel()
	model := New(nil, 0)
	idle := groupRead(5, 777, 10*second)
	busy := func(usage, end uint64) *v1.ResourceGroup { return groupRead(6, usage, end) }
	model.updateGroupCPU(records(idle, busy(0, 10*second)), collection(10*second-second/2))
	model.updateGroupCPU(records(idle, busy(500_000, 11*second)), collection(11*second-second/2))
	if _, known := model.groups.cores[5]; known {
		t.Fatalf("one later collection is not enough yet: %v", model.groups.cores)
	}
	model.updateGroupCPU(records(idle, busy(900_000, 12*second)), collection(12*second-second/2))
	if rate, known := model.groups.cores[5]; !known || rate != 0 {
		t.Fatalf("idle group cores = %v (known %v), want a known 0", rate, known)
	}
	if rate := model.groups.cores[6]; rate < 0.39 || rate > 0.41 {
		t.Fatalf("busy group cores = %v", rate)
	}
	// Without any later collection (a stalled stream) the previous value stays; nothing is invented.
	before := model.groups.cores[6]
	model.updateGroupCPU(records(idle, busy(900_000, 12*second)), collection(12*second-second/2))
	if model.groups.cores[6] != before {
		t.Fatal("a repeated batch changed a rate")
	}
}

func TestGroupRootValidationMatchesTheBroker(t *testing.T) {
	t.Parallel()
	for root, want := range map[string]bool{
		".": true, "system.slice": true, "machine.slice/lxc": true,
		"": false, "/abs": false, "a//b": false, "a/../b": false, "./a": false, "a\x1b": false,
	} {
		if got := validRootText(root); got != want {
			t.Errorf("validRootText(%q) = %v", root, got)
		}
	}
}

func TestGroupNamesStayDistinguishableBelowTheRootAndBesideDetails(t *testing.T) {
	t.Parallel()
	model := New(nil, 0)
	model.groups.root = "system.slice"
	first := "system.slice/docker-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1111"
	if got := model.relativeGroupPath(first); strings.HasPrefix(got, "system.slice") {
		t.Fatalf("path %q kept the root", got)
	}
	if got := model.relativeGroupPath("system.slice"); got != "." {
		t.Fatalf("root = %q", got)
	}
	// The table narrows beside the detail pane; the name keeps room and both of its ends.
	table := ui.NewTable(groupColumns()...)
	table.Resize(70, 6)
	rows := &observationRows{model: model, visible: []int{0, 1}, items: []observationRow{
		{record: records(groupRead(1, 1, second))[0], mode: groupRows, identity: "a"},
		{record: records(groupRead(2, 1, second))[0], mode: groupRows, identity: "b"},
	}}
	rows.items[0].record.GetResourceGroup().Ref.Path = first
	rows.items[1].record.GetResourceGroup().Ref.Path = strings.Replace(first, "1111", "2222", 1)
	table.Sync(rows)
	view := table.View(ui.NewTheme(true, true), rows)
	if !strings.Contains(view, "1111") || !strings.Contains(view, "2222") {
		t.Fatalf("two groups that differ at the end look equal:\n%s", view)
	}
}
