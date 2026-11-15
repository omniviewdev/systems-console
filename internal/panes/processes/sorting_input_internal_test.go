package processes

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func resourceInputModel() *Model {
	model := New(ui.NewTheme(false, true))
	model.active, model.committed, model.continuous = true, true, true
	model.Resize(120, 30)
	references := []*v1.ProcessRef{
		{HostId: "host", BootId: "boot", Namespace: "host", Pid: 1, StartToken: 10},
		{HostId: "host", BootId: "boot", Namespace: "host", Pid: 2, StartToken: 20},
		{HostId: "host", BootId: "boot", Namespace: "host", Pid: 3, StartToken: 30},
	}
	processes := []*v1.Process{
		{Ref: references[0], Name: "parent", CpuCores: new(0.2), RssBytes: new(uint64(8192))},
		{Ref: references[1], Parent: references[0], Name: "hot", CpuCores: new(1.5), RssBytes: new(uint64(4096))},
		{Ref: references[2], Parent: references[1], Name: "large", RssBytes: new(uint64(16384))},
	}
	records := make([]*v1.Record, len(processes))
	for index, process := range processes {
		records[index] = &v1.Record{Id: process.GetName(), Value: &v1.Record_Process{Process: process}}
	}
	model.installForest(records)
	return model
}

func TestResourceKeysOrderGloballyWithoutChangingSelectedLifetime(t *testing.T) {
	t.Parallel()
	model := resourceInputModel()
	selected := model.table.Selected()
	model.processKey(tea.KeyPressMsg{Code: 'c', Text: "c"})
	assertVisibleProcessOrder(t, model, 2, 1, 3)
	if model.table.Selected() != selected || !model.order.Flat {
		t.Fatal("CPU sorting moved selection to another lifetime or retained tree nesting")
	}
	model.processKey(tea.KeyPressMsg{Code: 'm', Text: "m"})
	assertVisibleProcessOrder(t, model, 3, 1, 2)
	if model.table.Selected() != selected {
		t.Fatal("memory sorting changed selected lifetime")
	}
	model.processKey(tea.KeyPressMsg{Code: 's', Text: "s"})
	assertVisibleProcessOrder(t, model, 2, 1, 3)
	model.processKey(tea.KeyPressMsg{Code: 'p', Text: "p"})
	assertVisibleProcessOrder(t, model, 1, 2, 3)
	if model.order.Flat || model.table.Selected() != selected {
		t.Fatal("PID tree mode lost verified structure or stable selection")
	}
}

func TestDiagnosticEscapeReturnsToSameProcessAndDoesNotNavigate(t *testing.T) {
	t.Parallel()
	model := resourceInputModel()
	selected := model.table.Selected()
	model.input(tea.KeyPressMsg{Code: 'd', Text: "d"})
	if !model.diagnostics {
		t.Fatal("diagnostics did not open explicitly")
	}
	model.input(tea.KeyPressMsg{Code: tea.KeyDown})
	if model.table.Selected() != selected {
		t.Fatal("diagnostic scrolling navigated the underlying process table")
	}
	model.input(tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.diagnostics || model.table.Selected() != selected {
		t.Fatal("Escape did not return from diagnostics to the same process")
	}
	model.input(tea.KeyPressMsg{Code: tea.KeyDown})
	if model.table.Selected() == selected {
		t.Fatal("process navigation remained trapped after diagnostic dismissal")
	}
}

func assertVisibleProcessOrder(t *testing.T, model *Model, pids ...uint32) {
	t.Helper()
	if len(model.rows.items) != len(pids) {
		t.Fatalf("visible process count = %d, want %d", len(model.rows.items), len(pids))
	}
	for index, pid := range pids {
		if got := model.rows.items[index].Record.GetProcess().GetRef().GetPid(); got != pid {
			t.Fatalf("row %d PID = %d, want %d", index, got, pid)
		}
	}
}
