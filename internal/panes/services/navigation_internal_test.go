package services

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

func navigationServiceModel(t *testing.T, manager string) (*Model, *recordingSDK) {
	t.Helper()
	model, sdk := serviceModel(t)
	records := []*v1.Record{serviceRecord("alpha.service", 72), serviceRecord("beta.service", 81)}
	for index, record := range records {
		native := record.GetService()
		native.Manager = manager
		native.Description = strings.Repeat("Received native description with readable detail words. ", 80)
		if manager == managerLaunchd {
			native.Name = "com.example." + strconv.Itoa(index)
			native.Scope = "user/501"
		}
	}
	if manager == managerLaunchd {
		model.metadata.Source = sourceDarwinLaunchd
		model.syncNativeTable()
	}
	model.rows.reset(records)
	model.rows.filter("")
	model.table.Sync(&model.rows)
	return model, sdk
}

func TestEnterInspectionKeepsUnitSelectionNavigable(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		name     string
		manager  string
		complete bool
	}{
		{name: "pending systemd", manager: "systemd"},
		{name: "verified systemd", manager: "systemd", complete: true},
		{name: "read-only launchd", manager: managerLaunchd},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()
			assertEnterInspectionNavigation(t, scenario.manager, scenario.complete)
		})
	}
}

func assertEnterInspectionNavigation(t *testing.T, manager string, complete bool) {
	t.Helper()
	model, sdk := navigationServiceModel(t, manager)
	sdk.inspection = inspection(":1.100", v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP)
	selected := model.table.Selected()
	_, command := model.Update(key("enter"))
	if (command == nil) != (manager == managerLaunchd) {
		t.Fatal("Enter changed native read-only inspection routing")
	}
	if complete {
		model.Update(command())
		if model.inspection == nil || !strings.Contains(model.View().Content, "VERIFIED") {
			t.Fatal("completed inspection did not update the selected observation")
		}
	}
	if model.details || model.diagnostics || model.CapturesInput() ||
		!strings.Contains(model.View().Content, "list focus") {
		t.Fatal("Enter moved focus away from unit navigation")
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if model.table.Selected() == selected || model.inspection != nil || model.confirm != nil {
		t.Fatal("arrow navigation retained selection or stale inspection authority after Enter")
	}
	if command != nil && !complete {
		model.Update(command())
		if model.inspection != nil || model.confirm != nil || model.inspectPending {
			t.Fatal("late inspection restored authority after navigating to another unit")
		}
	}
	model.Update(key("esc"))
	model.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if model.table.Selected() != selected || model.CapturesInput() || len(sdk.executions) != 0 {
		t.Fatal("Esc did not preserve safe list navigation after inspection")
	}
	if manager == managerLaunchd && len(sdk.inspections) != 0 {
		t.Fatal("launchd observation called service control inspection")
	}
}

type serviceInspectionFocus struct {
	name  string
	title string
	key   tea.KeyPressMsg
}

func TestFocusedInspectionHasVisibleExitAndKeepsGlobalKeysFree(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 21}, {120, 37}, {48, 12}} {
		for _, focus := range []serviceInspectionFocus{
			{name: "details", key: tea.KeyPressMsg{Code: tea.KeyTab}, title: "Details focus"},
			{name: "diagnostics", key: key("d"), title: "Diagnostics focus"},
		} {
			for _, exit := range []tea.KeyPressMsg{{Code: tea.KeyEscape}, {Code: tea.KeyTab}} {
				name := strconv.Itoa(size[0]) + "x" + strconv.Itoa(size[1]) + "/" + focus.name + "/" + exit.String()
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					assertFocusedInspectionNavigation(t, size, focus, exit)
				})
			}
		}
	}
}

func assertFocusedInspectionNavigation(
	t *testing.T, size [2]int, focus serviceInspectionFocus, exit tea.KeyPressMsg,
) {
	t.Helper()
	model, sdk := navigationServiceModel(t, "systemd")
	model.Resize(size[0], size[1])
	model.metadata.Limitations = make([]string, 60)
	for index := range model.metadata.GetLimitations() {
		model.metadata.Limitations[index] = "Native coverage includes received services only"
	}
	selected := model.table.Selected()
	model.Update(focus.key)
	view := model.View().Content
	if model.CapturesInput() || !strings.Contains(view, focus.title) ||
		!strings.Contains(view, "Esc/Tab list") {
		t.Fatal("scroll focus hid its exit or captured global navigation/help")
	}
	assertServiceAllocation(t, model, size[0], size[1])
	model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if model.detailOffset == 0 || model.table.Selected() != selected {
		t.Fatal("focused arrow did not scroll without changing the selected unit")
	}
	model.Update(exit)
	if model.details || model.diagnostics || model.detailOffset != 0 || model.CapturesInput() {
		t.Fatal("Esc/Tab did not return directly to unit navigation")
	}
	if !strings.Contains(model.View().Content, "list focus") {
		t.Fatal("return to list did not expose current focus")
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if model.table.Selected() == selected || len(sdk.inspections) != 0 || len(sdk.executions) != 0 {
		t.Fatal("focus navigation failed or caused a native control request")
	}
}

func TestPendingInspectionKeepsDetailExitVisible(t *testing.T) {
	t.Parallel()
	model, sdk := navigationServiceModel(t, "systemd")
	sdk.inspection = inspection(":1.101", v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP)
	_, command := model.Update(key("enter"))
	if command == nil {
		t.Fatal("Enter did not request exact-unit inspection")
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if !strings.Contains(model.View().Content, "Esc/Tab list") || model.CapturesInput() {
		t.Fatal("pending inspection hid its focus exit or trapped pane switching")
	}
	model.Update(key("esc"))
	model.Update(command())
	if model.inspectPending || model.inspection != nil || model.confirm != nil || model.details ||
		model.CapturesInput() {
		t.Fatal("Esc did not cancel inspection and restore navigation")
	}
}

func TestUninspectedActionsKeepListFocus(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"s", "x", "r", "l"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			model, sdk := navigationServiceModel(t, "systemd")
			selected := model.table.Selected()
			_, command := model.Update(key(action))
			if command != nil || model.details || model.CapturesInput() || model.confirm != nil {
				t.Fatal("uninspected action acquired authority or stole list focus")
			}
			model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			if model.table.Selected() == selected || len(sdk.inspections) != 0 || len(sdk.executions) != 0 {
				t.Fatal("uninspected action trapped navigation or contacted native control")
			}
		})
	}
}

func TestConfirmationCapturesUntilCancelRestoresListFocus(t *testing.T) {
	t.Parallel()
	for _, cancel := range []string{"esc", "n"} {
		t.Run(cancel, func(t *testing.T) {
			t.Parallel()
			model, sdk := navigationServiceModel(t, "systemd")
			action := v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP
			inspectSelected(t, model, sdk, inspection(":1.102", action))
			model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
			confirmAction(t, model, sdk, action, ":1.103")
			selected := model.table.Selected()
			for _, input := range []tea.KeyPressMsg{
				key("enter"), {Code: tea.KeyTab}, key("4"), {Code: tea.KeyDown},
			} {
				_, command := model.Update(input)
				if command != nil || model.confirm == nil || !model.CapturesInput() ||
					model.table.Selected() != selected || len(sdk.executions) != 0 {
					t.Fatal("confirmation allowed navigation or an unintended action")
				}
			}
			model.Update(key(cancel))
			if model.confirm != nil || model.details || model.diagnostics || model.CapturesInput() {
				t.Fatal("confirmation cancel did not restore list focus")
			}
			model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			if model.table.Selected() == selected || len(sdk.executions) != 0 {
				t.Fatal("canceled confirmation trapped navigation or submitted an action")
			}
		})
	}
}

func TestLeavingInspectorCancelsUnsubmittedAction(t *testing.T) {
	t.Parallel()
	for _, receiveBeforeClose := range []bool{false, true} {
		t.Run(strconv.FormatBool(receiveBeforeClose), func(t *testing.T) {
			t.Parallel()
			model, sdk := navigationServiceModel(t, "systemd")
			action := v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP
			inspectSelected(t, model, sdk, inspection(":1.104", action))
			_, command := model.Update(key("x"))
			if command == nil {
				t.Fatal("granted action did not request fresh inspection")
			}
			message := command()
			if receiveBeforeClose {
				model.Update(message)
				if model.confirm == nil || !model.CapturesInput() {
					t.Fatal("fresh action inspection did not open captured confirmation")
				}
			}
			model.Close()
			model.Update(message)
			if model.active || model.inspectPending || model.confirm != nil || model.CapturesInput() ||
				len(sdk.executions) != 0 {
				t.Fatal("leaving the pane retained authority or submitted an unconfirmed action")
			}
		})
	}
}
