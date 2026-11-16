package services

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func presentationField(t *testing.T, lines []string, label string) string {
	t.Helper()
	for _, line := range lines {
		plain := ansi.Strip(line)
		if strings.HasPrefix(plain, label+" ") {
			return strings.TrimSpace(strings.TrimPrefix(plain, label))
		}
	}
	t.Fatalf("missing %s field", label)
	return ""
}

func assertSampledPresentationPID(t *testing.T, shownPID string, pid uint32) {
	t.Helper()
	if pid == 0 {
		if !strings.Contains(shownPID, labelUnknown) {
			t.Fatal("sampled PID absence became a known process association")
		}
		return
	}
	if shownPID != strconv.FormatUint(uint64(pid), 10) {
		t.Fatal("sampled PID association changed meaning")
	}
}

func assertPassiveServicePresentation(t *testing.T, model *Model, sdk *recordingSDK) {
	t.Helper()
	model.View()
	if len(sdk.inspections) != 0 || len(sdk.executions) != 0 || model.confirm != nil || model.CapturesInput() {
		t.Fatal("received presentation queried native control or acquired input ownership")
	}
}

func assertEscapedControlValues(t *testing.T, content string, values ...string) {
	t.Helper()
	plain := ansi.Strip(content)
	for _, value := range values {
		if strings.Contains(content, value) || !strings.Contains(plain, ui.Safe(value)) {
			t.Fatalf("native control text was interpreted or escaped facts were lost: %q", value)
		}
	}
}

func TestLaunchdPresentationDoesNotInferStateFromPIDOrLastExit(t *testing.T) {
	t.Parallel()
	for _, pid := range []uint32{0, 91} {
		t.Run(strconv.FormatUint(uint64(pid), 10), func(t *testing.T) {
			t.Parallel()
			model, sdk := serviceModel(t)
			native := &v1.Service{
				Name: "com.example.job", Manager: managerLaunchd, LoadState: "loaded",
				ActiveState: labelUnknown, MainPid: pid, SubState: "last-exit-status:0",
			}
			model.metadata.Source = sourceDarwinLaunchd
			model.rows.reset([]*v1.Record{{Id: native.GetName(), Value: &v1.Record_Service{Service: native}}})
			model.rows.filter("")
			model.syncNativeTable()
			model.table.Sync(&model.rows)

			lines := model.inspectorSummary()
			state := presentationField(t, lines, "State")
			if !strings.Contains(state, labelUnknown) || strings.Contains(state, "running") ||
				strings.Contains(state, "inactive") {
				t.Fatal("unknown launchd state became a running or stopped assertion")
			}
			if presentationField(t, lines, "Scope") != labelUnknown ||
				presentationField(t, lines, "Last exit") != native.GetSubState() {
				t.Fatal("missing scope or historical last-exit evidence changed meaning")
			}
			assertSampledPresentationPID(t, presentationField(t, lines, "PID"), pid)
			for _, line := range lines {
				if strings.HasPrefix(ansi.Strip(line), "Links ") {
					t.Fatal("launchd presentation invented dependency counts")
				}
			}
			assertPassiveServicePresentation(t, model, sdk)
		})
	}
}

func TestVerifiedPresentationPreservesMissingAndExplicitZeroProperties(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		name string
		pid  *uint32
		want string
	}{
		{name: "missing", want: labelUnknown},
		{name: "explicit zero", pid: new(uint32(0)), want: "0"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()
			model, sdk := serviceModel(t)
			result := inspection(":1.400")
			result.ActiveState, result.SubState, result.LoadState = nil, nil, nil
			result.MainPid = scenario.pid
			inspectSelected(t, model, sdk, result)

			lines := model.inspectorSummary()
			if state := presentationField(
				t,
				lines,
				"State",
			); !strings.Contains(state, labelUnknown) ||
				strings.Contains(state, "active") {
				t.Fatal("missing inspected state fell back to a sampled active state")
			}
			if presentationField(t, lines, "PID") != scenario.want ||
				presentationField(t, lines, "Substate") != labelUnknown {
				t.Fatal("inspected property presence was lost")
			}
			if native := presentationField(
				t,
				lines,
				"Native",
			); !strings.Contains(native, labelUnknown) ||
				strings.Contains(native, "loaded") {
				t.Fatal("missing inspected load state fell back to sampled native facts")
			}
			model.View()
			if command := model.requestAction(v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP); command != nil ||
				model.confirm != nil || len(sdk.executions) != 0 || len(sdk.inspections) != 1 {
				t.Fatal("presentation enabled an action without an explicit grant")
			}
		})
	}
}

func TestServiceInspectorClipsStyledEscapedFactsWithinTerminalSizes(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 24}, {120, 40}, {80, 21}, {120, 37}} {
		t.Run(strconv.Itoa(size[0])+"x"+strconv.Itoa(size[1]), func(t *testing.T) {
			t.Parallel()
			model, sdk := serviceModel(t)
			model.theme = ui.NewTheme(true, false)
			model.Resize(size[0], size[1])
			native := model.rows.records[0].native
			native.Name = "svc\x1b[2J"
			native.ActiveState = "future\x1b[31m"
			native.SubState = "sub\rstate"
			native.LoadState = "load\tstate"
			native.Description = "remote\x1b]0;title\a words"
			model.rows.records[0].scope = "user/\x1b[2J"

			layout := model.layout()
			view := model.inspectorView(layout.inspectorWidth, layout.inspectorHeight)
			lines := model.inspectorSummary()
			if len(lines) < 5 {
				t.Fatal("selected service lost core inspector facts")
			}
			for _, line := range lines[:5] {
				if !strings.Contains(view, ui.Clip(line, layout.inspectorWidth-frameBorderSize)) {
					t.Fatal("core fact was hidden or trusted row styles were escaped again")
				}
			}
			assertEscapedControlValues(
				t,
				view,
				native.GetName(),
				native.GetActiveState(),
				native.GetSubState(),
				native.GetLoadState(),
				model.rows.records[0].scope,
			)
			assertEscapedControlValues(t, strings.Join(model.detailLines(), "\n"), native.GetDescription())
			assertServiceAllocation(t, model, size[0], size[1])
			model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
			assertServiceAllocation(t, model, size[0], size[1])
			assertPassiveServicePresentation(t, model, sdk)
		})
	}
}
