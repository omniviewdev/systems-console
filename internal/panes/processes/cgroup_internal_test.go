package processes

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/ui"
)

// Membership matches whole path components of the cgroup v2 line, as the broker decides it.
func TestCgroupSubtreeMatchesWholeComponentsOfTheV2Line(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		cgroup, subtree string
		want            bool
	}{
		{"0::/lxc/201", "lxc/201", true},
		{"0::/lxc/201/ns/user.slice", "lxc/201", true},
		{"0::/lxc/2010", "lxc/201", false},
		{"0::/lxc.monitor/201", "lxc/201", false},
		{"12:memory:/lxc/201\n0::/system.slice", "lxc/201", false},
		{"12:memory:/lxc/201", "lxc/201", false},
		{"", "lxc/201", false},
		{"0::/", ".", true},
		{"0::/system.slice/a.service", ".", true},
	} {
		if got := inSubtree(test.cgroup, test.subtree); got != test.want {
			t.Errorf("inSubtree(%q, %q) = %v", test.cgroup, test.subtree, got)
		}
	}
	for subtree, want := range map[string]bool{
		".": true, "lxc/201": true, "qemu.slice/300.scope": true,
		"": false, "/lxc": false, "lxc//201": false, "lxc/../201": false, "lxc/\x1b[2J": false,
	} {
		if got := validSubtree(subtree); got != want {
			t.Errorf("validSubtree(%q) = %v", subtree, got)
		}
	}
}

func processRecord(name, cgroup string) *v1.Record {
	return &v1.Record{Id: name, Value: &v1.Record_Process{Process: &v1.Process{
		Name: name, Cgroup: cgroup, Ref: &v1.ProcessRef{Pid: 7, StartToken: 1},
	}}}
}

// A broker built before the selector ignores it and returns every process. None of its records may be shown
// as a member of the group; the pane states that the broker does not support the filter.
func TestCgroupFilterIgnoredByAnOlderBrokerShowsNoMembers(t *testing.T) {
	t.Parallel()
	model := New(ui.NewTheme(false, true))
	model.Resize(100, 30)
	model.active, model.sessionEpoch, model.viewEpoch = true, 3, 1
	model.sdkView = &client.View{}
	model.cgroup.subtree = "lxc/201"
	stamp := model.nextStamp()
	model.watchStamp = stamp
	outside := processRecord("outsider", "0::/system.slice/cron.service")
	// The check runs before the SDK view takes the batch, so no record of it is ever installed.
	model.Update(watchBatchMsg{stamp: stamp, batches: []*v1.Batch{
		{Kind: v1.EventKind_SNAPSHOT, Records: []*v1.Record{outside}},
	}})
	content := ansi.Strip(model.View().Content)
	if strings.Contains(content, "outsider") || model.forest.Len() != 0 {
		t.Fatalf("a record outside the group was shown:\n%s", content)
	}
	if !strings.Contains(content, "Not supported by this broker") {
		t.Fatalf("no unsupported state:\n%s", content)
	}
	if model.subscription != nil || model.continuous {
		t.Fatal("the watch of a broker that ignored the filter kept running")
	}
	deleted := &v1.Batch{Kind: v1.EventKind_DELETE, Records: []*v1.Record{{Id: "gone"}}}
	if model.cgroup.filterIgnoredBy(deleted) {
		t.Fatal("a delete without a cgroup was taken as a broker that ignored the filter")
	}
	inside := &v1.Batch{Kind: v1.EventKind_SNAPSHOT, Records: []*v1.Record{processRecord("member", "0::/lxc/201/init")}}
	if model.cgroup.filterIgnoredBy(inside) {
		t.Fatal("a member of the group was taken as a broker that ignored the filter")
	}
}

// A process without a CPU value is counted and explained, never shown as 0%.
func TestProcessesWithoutCPUAreCountedAndExplained(t *testing.T) {
	t.Parallel()
	measured := processRecord("busy", "")
	measured.GetProcess().CpuCores = new(0.0)
	first := processRecord("new", "")
	if got := missingCPU([]*v1.Record{measured, first}); got != 1 {
		t.Fatalf("missing CPU = %d, want 1", got)
	}
	if got := cpuValueText(measured.GetProcess()); got != "0.0%" {
		t.Fatalf("measured zero = %q", got)
	}
	if got := cpuValueText(
		first.GetProcess(),
	); strings.Contains(got, "0.0%") ||
		!strings.Contains(got, "earlier sample") {
		t.Fatalf("absent CPU = %q", got)
	}
	model := New(ui.NewTheme(false, true))
	model.Resize(120, 30)
	model.cpuMissing = 1
	if !strings.Contains(ansi.Strip(model.summaryLine()), "1 without CPU") {
		t.Fatalf("summary = %q", ansi.Strip(model.summaryLine()))
	}
}
