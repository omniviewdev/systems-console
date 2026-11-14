package services

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

func assertServiceAllocation(t *testing.T, model *Model, width, height int) {
	t.Helper()
	lines := strings.Split(model.View().Content, "\n")
	if len(lines) != height {
		t.Fatalf("rendered %d rows; allocation has %d", len(lines), height)
	}
	for index, line := range lines {
		if actual := ansi.StringWidth(line); actual != width {
			t.Fatalf("row %d rendered %d cells; allocation has %d", index, actual, width)
		}
	}
}

func TestManagerViewsFillTheirAllocation(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 21}, {120, 37}, {48, 12}, {20, 5}} {
		t.Run(strconv.Itoa(size[0])+"x"+strconv.Itoa(size[1]), func(t *testing.T) {
			t.Parallel()
			model, sdk := serviceModel(t)
			model.Resize(size[0], size[1])
			model.rows.records[0].native.Description = strings.Repeat("Native service description ", 20)
			model.metadata.Partial = true
			model.gap = true
			assertServiceAllocation(t, model, size[0], size[1])

			model.Update(key("/"))
			assertServiceAllocation(t, model, size[0], size[1])
			model.Update(key("esc"))
			model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
			assertServiceAllocation(t, model, size[0], size[1])
			model.Update(key("d"))
			assertServiceAllocation(t, model, size[0], size[1])

			action := v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP
			inspectSelected(t, model, sdk, inspection(":1.90", action))
			assertServiceAllocation(t, model, size[0], size[1])
			confirmAction(t, model, sdk, action, ":1.91")
			assertServiceAllocation(t, model, size[0], size[1])
			model.scrollConfirmation(maxDetailLines)
			assertServiceAllocation(t, model, size[0], size[1])
		})
	}
}

func TestManagerSelectionStaysVisibleAfterResize(t *testing.T) {
	t.Parallel()
	model, _ := serviceModel(t)
	records := make([]*v1.Record, 1000)
	for index := range records {
		records[index] = serviceRecord("unit-"+strconv.Itoa(index)+".service", uint32(index+1))
	}
	model.rows.reset(records, model.metadata)
	model.rows.filter("")
	model.table.Sync(&model.rows)
	model.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	selected := model.table.Selected()
	for _, size := range [][2]int{{80, 21}, {120, 37}, {48, 12}} {
		model.Resize(size[0], size[1])
		assertServiceAllocation(t, model, size[0], size[1])
		view := model.View().Content
		if model.table.Selected() != selected || !strings.Contains(view, "unit-999.service") {
			t.Fatal("resizing hid or changed the selected unit")
		}
		if strings.Count(view, ".service") > size[1] {
			t.Fatal("rendered rows outside the visible allocation")
		}
	}
}

func TestDetailFocusUsesOnlyReceivedData(t *testing.T) {
	t.Parallel()
	model, sdk := serviceModel(t)
	model.Resize(80, 21)
	const descriptionPhrase = "unbrokenword descriptionword boundaryword "
	description := strings.Repeat(descriptionPhrase, 20)
	model.rows.records[0].native.Description = description
	selected := model.table.Selected()
	_, command := model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if command != nil || !model.details || !model.CapturesInput() || len(sdk.inspections) != 0 {
		t.Fatal("opening received details started inspection or failed to focus the drawer")
	}
	content := strings.Join(model.detailLines(), "\n")
	for word := range strings.FieldsSeq(descriptionPhrase) {
		if strings.Count(content, word) != strings.Count(description, word) {
			t.Fatal("description wrapping split a word that fits within the drawer")
		}
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	if model.detailOffset == 0 || model.table.Selected() != selected {
		t.Fatal("focused detail paging moved the selected unit or did not scroll")
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if model.details || model.CapturesInput() || model.detailOffset != 0 {
		t.Fatal("toggling details failed to release list navigation")
	}
}
