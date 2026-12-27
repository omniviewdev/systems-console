package processes

import (
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/hostile"
	"github.com/omniviewdev/systems-console/internal/ui"
)

// TestHostileRemoteTextNeverReachesTheTerminal fills every string of the process record and of every
// typed detail and inventory result with hostile text, then renders each reachable view.
func TestHostileRemoteTextNeverReachesTheTerminal(t *testing.T) {
	t.Parallel()
	for index, text := range hostile.Text() {
		record, _ := hostile.Alternatives(&v1.Record{Id: "p"}, "value", text)["process"].(*v1.Record)
		record.Id = "p"
		reference := record.GetProcess().GetRef()
		reference.Pid, reference.StartToken = 1, 1

		detail := &v1.ProcessDetail{}
		hostile.Fill(detail, text)
		batch := &v1.Batch{Metadata: &v1.Metadata{}}
		hostile.Fill(batch.GetMetadata(), text)
		lines := detailPreview(record.GetProcess(), batch.GetMetadata())
		lines = append(lines, memoryFacts(detail)...)
		lines = append(lines, usageFacts(detail)...)
		lines = append(lines, namespaceFacts(detail.GetNamespaces())...)
		lines = append(lines, cgroupFacts(detail.GetCgroup())...)

		model := New(ui.NewTheme(true, true))
		model.Resize(120, 40)
		model.active, model.committed, model.continuous = true, true, true
		model.profileControl, model.nativeControl, model.profileDetail, model.profileInventory = true, true, true, true
		model.metadata = batch.GetMetadata()
		model.installForest([]*v1.Record{record})
		key := model.table.Selected()
		model.detailsOpen, model.detailKey, model.detailStamp = true, key, model.nextStamp()
		model.sessionEpoch = model.detailStamp.session
		model.applyDetail(&detailMsg{key: key, stamp: model.detailStamp, lines: lines, status: text})

		for _, section := range []v1.ProcessInventorySection{
			v1.ProcessInventorySection_PROCESS_INVENTORY_SECTION_FILES,
			v1.ProcessInventorySection_PROCESS_INVENTORY_SECTION_CONNECTIONS,
			v1.ProcessInventorySection_PROCESS_INVENTORY_SECTION_THREADS,
		} {
			inventory := &v1.ProcessInventory{Section: section}
			hostile.Fill(inventory, text)
			result := inventoryLines(&v1.Batch{ProcessInventory: inventory, Metadata: batch.GetMetadata()})
			model.inventoryName, model.inventoryKey, model.inventoryStamp = text, key, model.nextStamp()
			model.applyInventory(&inventoryMsg{
				key: key, stamp: model.inventoryStamp, lines: result.lines, status: result.status + text,
			})
			for _, diagnostics := range []bool{false, true} {
				model.diagnostics = diagnostics
				model.layout()
				if leak, found := hostile.Leak(model.View().Content); found {
					t.Errorf("variant %d section %v diagnostics=%v leaked %s", index, section, diagnostics, leak)
				}
			}
		}
		model.diagnostics = false
		renderStatuses(t, model, text, index)
		model.confirmSignal(signalTerminate, "TERM")
		if model.confirmation == nil {
			t.Fatal("hostile fixture could not open a confirmation to render")
		}
		model.actionStatus = text // confirmSignal sets its own status, so set the hostile one afterwards
		model.confirmInput.Blur() // the local text cursor is styled with escapes; only remote text is under test
		model.layout()
		if leak, found := hostile.Leak(model.View().Content); found {
			t.Errorf("variant %d confirmation leaked %s", index, leak)
		}
	}
}

func renderStatuses(t *testing.T, model *Model, text string, index int) {
	t.Helper()
	model.diagnostics = false
	for _, status := range []string{"action", "notice", "watch"} {
		model.actionStatus, model.notice, model.watchStatus = "", "", ""
		switch status {
		case "action":
			model.actionStatus = text
		case "notice":
			model.notice = text
		case "watch":
			model.watchStatus = text
		}
		model.layout()
		if leak, found := hostile.Leak(model.View().Content); found {
			t.Errorf("variant %d %s status leaked %s", index, status, leak)
		}
	}
}
