package services

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/ui"
)

type recordingSDK struct {
	inspection  *v1.ServiceControlInspectResult
	inspectErr  error
	execution   *v1.ServiceControlExecuteResult
	executeErr  error
	inspections []*v1.ServiceControlInspectRequest
	executions  []*v1.ServiceControlExecuteRequest
}

func (*recordingSDK) InstanceID() string { return "broker-1" }

func (*recordingSDK) Watch(context.Context, *v1.Request) (*client.Subscription, error) {
	return nil, errors.New("unexpected watch execution in control-state test")
}

func (sdk *recordingSDK) ServiceInspect(
	_ context.Context,
	request *v1.ServiceControlInspectRequest,
) (*v1.ServiceControlInspectResult, error) {
	sdk.inspections = append(sdk.inspections, request)
	return sdk.inspection, sdk.inspectErr
}

func (*recordingSDK) Call(context.Context, *v1.Request) (*v1.Batch, error) {
	return nil, &client.Error{Code: v1.Code_UNSUPPORTED, Message: "unit properties are not part of this fixture"}
}

func (*recordingSDK) ServiceProcesses(
	context.Context, *v1.ServiceProcessesRequest,
) (*v1.ServiceProcessesSnapshot, error) {
	return nil, &client.Error{Code: v1.Code_UNSUPPORTED, Message: "service processes are not part of this fixture"}
}

func (sdk *recordingSDK) ServiceExecute(
	_ context.Context,
	request *v1.ServiceControlExecuteRequest,
) (*v1.ServiceControlExecuteResult, error) {
	sdk.executions = append(sdk.executions, request)
	return sdk.execution, sdk.executeErr
}

func serviceModel(t *testing.T) (*Model, *recordingSDK) {
	t.Helper()
	model := New(ui.NewTheme(true, true))
	model.Resize(120, 40)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	sdk := &recordingSDK{}
	model.ctx, model.cancel = ctx, cancel
	model.sdk = sdk
	model.active = true
	model.session, model.view, model.watch = 1, 1, 1
	model.host = "operator@production.example:2222 (production)"
	model.metadata = &v1.Metadata{
		Source:           sourceSystemdSystemBus,
		HostId:           "native-production-host",
		ObservedUnixNano: time.Now().UnixNano(),
	}
	model.observed = model.metadata.GetObservedUnixNano()
	model.committed = &client.View{}
	model.rows.reset([]*v1.Record{serviceRecord("alpha.service", 72)})
	model.rows.filter("")
	model.table.Sync(&model.rows)
	model.live = true
	return model, sdk
}

func serviceRecord(unit string, pid uint32) *v1.Record {
	return &v1.Record{Id: unit, Value: &v1.Record_Service{Service: &v1.Service{
		Name: unit, Manager: "systemd", Scope: "system", LoadState: "loaded",
		ActiveState: "active", SubState: "running", MainPid: pid,
	}}}
}

func inspection(generation string, actions ...v1.ServiceControlAction) *v1.ServiceControlInspectResult {
	return &v1.ServiceControlInspectResult{
		Reference: &v1.ServiceControlRef{
			InstanceId:        "broker-1",
			Manager:           "systemd",
			Scope:             "system",
			Unit:              "alpha.service",
			ManagerGeneration: generation,
		},
		LoadState:      new("loaded"),
		ActiveState:    new("active"),
		SubState:       new("running"),
		MainPid:        new(uint32(72)),
		AllowedActions: actions,
	}
}

func inspectSelected(t *testing.T, model *Model, sdk *recordingSDK, result *v1.ServiceControlInspectResult) {
	t.Helper()
	sdk.inspection = result
	command := model.beginInspect(v1.ServiceControlAction_SERVICE_CONTROL_ACTION_UNSPECIFIED)
	if command == nil {
		t.Fatal("exact-unit inspection produced no command")
	}
	model.Update(command())
	if model.inspection == nil {
		t.Fatalf("native inspection was not accepted: %s", model.notice)
	}
}

func confirmAction(t *testing.T, model *Model, sdk *recordingSDK, action v1.ServiceControlAction, generation string) {
	t.Helper()
	sdk.inspection = inspection(generation, action)
	command := model.requestAction(action)
	if command == nil {
		t.Fatalf("granted action did not request fresh inspection: %s", model.notice)
	}
	model.Update(command())
	if model.confirm == nil {
		t.Fatalf("fresh granted action produced no confirmation: %s", model.notice)
	}
}

func key(value string) tea.KeyPressMsg {
	if value == "enter" {
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	}
	if value == "esc" {
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	}
	return tea.KeyPressMsg{Code: rune(value[0]), Text: value}
}

func TestOnlyFreshExplicitGrantOpensExactConfirmation(t *testing.T) {
	t.Parallel()
	model, sdk := serviceModel(t)
	action := v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP
	inspectSelected(t, model, sdk, inspection(":1.10", action))
	if command := model.requestAction(
		v1.ServiceControlAction_SERVICE_CONTROL_ACTION_START,
	); command != nil ||
		model.confirm != nil {
		t.Fatal("ungranted action became executable")
	}
	if len(sdk.inspections) != 1 || len(sdk.executions) != 0 {
		t.Fatal("ungranted action contacted native control")
	}
	confirmAction(t, model, sdk, action, ":1.11")
	if len(sdk.inspections) != 2 || model.confirm.target.GetManagerGeneration() != ":1.11" {
		t.Fatal("cached inspection authorized confirmation")
	}
	selector := sdk.inspections[1]
	if selector.GetUnit() != "alpha.service" || selector.GetManager() != "systemd" || selector.GetScope() != "system" {
		t.Fatalf("inspection lost exact native selector: %v", selector)
	}
	text := strings.Join(model.confirmLines(), "\n")
	for _, required := range []string{"operator@production.example:2222", "alpha.service", "Action: stop", ":1.11", "Operational impact", "disrupt", "Enter does not submit"} {
		if !strings.Contains(text, required) {
			t.Fatalf("confirmation omitted %q: %s", required, text)
		}
	}
	if !model.CapturesInput() {
		t.Fatal("confirmation did not capture global navigation")
	}
	if _, command := model.Update(key("enter")); command != nil || len(sdk.executions) != 0 || model.confirm == nil {
		t.Fatal("Enter authorized or dismissed operation")
	}
}

func TestConfirmationSubmitsOnceWithImmutableInspectedReference(t *testing.T) {
	t.Parallel()
	model, sdk := serviceModel(t)
	action := v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RESTART
	inspectSelected(t, model, sdk, inspection(":1.20", action))
	confirmAction(t, model, sdk, action, ":1.21")
	target := copyReference(model.confirm.target)
	sdk.execution = &v1.ServiceControlExecuteResult{
		Target: copyReference(target), Action: action,
		Submission: v1.ServiceControlSubmission_SERVICE_CONTROL_SUBMISSION_SUBMITTED,
		Outcome:    v1.ServiceControlOutcome_SERVICE_CONTROL_OUTCOME_UNKNOWN, Job: "/org/freedesktop/systemd1/job/90",
	}
	_, command := model.Update(key("y"))
	if command == nil || !model.executing || model.confirm != nil || model.inspection != nil {
		t.Fatal("submission did not consume confirmation and inspection authority")
	}
	if _, duplicate := model.Update(key("y")); duplicate != nil {
		t.Fatal("repeated confirmation produced another command")
	}
	if duplicate := model.requestAction(action); duplicate != nil {
		t.Fatal("in-flight action allowed double submission")
	}
	// Mutating the delivered inspection cannot mutate an already captured execute request.
	sdk.inspection.Reference.ManagerGeneration = ":1.99"
	_, refresh := model.Update(command())
	if refresh != nil {
		t.Fatal("unknown native outcome triggered an automatic refresh/retry command")
	}
	if len(sdk.executions) != 1 || !sameReference(sdk.executions[0].GetTarget(), target) ||
		sdk.executions[0].GetAction() != action {
		t.Fatalf("submission did not preserve exact confirmed reference: %v", sdk.executions)
	}
	if model.executing || model.inspection != nil || model.confirm != nil {
		t.Fatal("unknown outcome retained reusable control authority")
	}
	text := strings.Join(model.executionLines(), "\n")
	if !strings.Contains(text, "Submission: submitted") || !strings.Contains(text, "Outcome: unknown") ||
		!strings.Contains(text, "job/90") {
		t.Fatalf("queued job was confused with completion: %s", text)
	}
}

func TestStaleAsyncInspectionsCannotRestoreAuthority(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"session", "view", "request", "selection"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			model, sdk := serviceModel(t)
			sdk.inspection = inspection(":1.30", v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP)
			command := model.beginInspect(v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP)
			message := command().(inspectMsg)
			switch scenario {
			case "session":
				message.stamp.session++
			case "view":
				// A→B→A can reuse a host identity, but never a pane activation epoch.
				model.view += 2
			case "request":
				message.id++
			case "selection":
				message.key = "another-native-unit"
			}
			model.Update(message)
			if model.inspection != nil || model.confirm != nil || !model.inspectPending {
				t.Fatal("stale inspection replaced active request or enabled control")
			}
		})
	}
}

func TestWrongOrMissingManagerGenerationFailsClosed(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"missing generation", "wrong unit", "wrong instance", "wrong scope"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			model, sdk := serviceModel(t)
			result := inspection(":1.40", v1.ServiceControlAction_SERVICE_CONTROL_ACTION_START)
			switch scenario {
			case "missing generation":
				result.Reference.ManagerGeneration = ""
			case "wrong unit":
				result.Reference.Unit = "beta.service"
			case "wrong instance":
				result.Reference.InstanceId = "restarted-broker"
			case "wrong scope":
				result.Reference.Scope = "user"
			}
			sdk.inspection = result
			model.Update(model.beginInspect(v1.ServiceControlAction_SERVICE_CONTROL_ACTION_START)())
			if model.inspection != nil || model.confirm != nil || model.inspectPending {
				t.Fatal("invalid native reference enabled action")
			}
		})
	}
}

func TestStaleGenerationRejectionNeverRetries(t *testing.T) {
	t.Parallel()
	model, sdk := serviceModel(t)
	action := v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RELOAD
	inspectSelected(t, model, sdk, inspection(":1.50", action))
	confirmAction(t, model, sdk, action, ":1.50")
	sdk.executeErr = &client.Error{Code: v1.Code_STALE_IDENTITY, Message: "native manager generation changed"}
	command := model.submitConfirmed()
	if command == nil {
		t.Fatal("reviewed confirmation produced no submission")
	}
	_, retry := model.Update(command())
	if retry != nil || model.executing || model.confirm != nil || model.inspection != nil {
		t.Fatal("stale generation retained authority or triggered retry")
	}
	if resubmission := model.requestAction(action); resubmission != nil || len(sdk.executions) != 1 {
		t.Fatal("stale-generation failure was resubmitted without inspection")
	}
	text := strings.Join(model.executionLines(), "\n")
	if !strings.Contains(text, "STALE_IDENTITY") || !strings.Contains(text, "not submitted") ||
		!strings.Contains(text, "no automatic retry") {
		t.Fatalf("stale generation was not presented honestly: %s", text)
	}
}

func TestRevokedGrantCannotReachConfirmation(t *testing.T) {
	t.Parallel()
	model, sdk := serviceModel(t)
	action := v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP
	inspectSelected(t, model, sdk, inspection(":1.60", action))
	sdk.inspection = inspection(":1.60")
	command := model.requestAction(action)
	model.Update(command())
	if model.confirm != nil || len(sdk.executions) != 0 || !strings.Contains(model.notice, "Policy changed") {
		t.Fatal("revoked exact-unit grant reached mutation confirmation")
	}
}

func TestLongConfirmationRequiresFullTargetReview(t *testing.T) {
	t.Parallel()
	model, sdk := serviceModel(t)
	action := v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP
	model.host = "operator@" + strings.Repeat("long-endpoint-", 24) + ":2222"
	inspectSelected(t, model, sdk, inspection(":1.70", action))
	confirmAction(t, model, sdk, action, ":1.70")
	model.Resize(48, 12)
	if model.confirmationReviewed() {
		t.Fatal("clipped target counted as fully reviewed")
	}
	if command := model.submitConfirmed(); command != nil || len(sdk.executions) != 0 {
		t.Fatal("hidden confirmation target was executable")
	}
	if !strings.Contains(strings.Join(model.confirmLines(), ""), model.host) {
		t.Fatal("wrapped confirmation discarded exact endpoint bytes")
	}
	model.scrollConfirmation(maxDetailLines)
	if !model.confirmationReviewed() {
		t.Fatal("confirmation could not scroll to complete exact target")
	}
	model.Resize(20, 5)
	if command := model.submitConfirmed(); command != nil {
		t.Fatal("undersized pane authorized control with hidden target")
	}
	model.Resize(48, 12)
	model.scrollConfirmation(maxDetailLines)
	if command := model.submitConfirmed(); command == nil {
		t.Fatal("reviewed full target could not be confirmed")
	}
}

func TestSearchCapturesButDetailFocusAllowsGlobalNavigation(t *testing.T) {
	t.Parallel()
	model, _ := serviceModel(t)
	model.Update(key("/"))
	if !model.CapturesInput() {
		t.Fatal("search did not capture global pane keys")
	}
	model.Update(key("4"))
	if model.search.Value() != "4" {
		t.Fatal("numeric pane key was not consumed as query text")
	}
	model.Update(key("esc"))
	if model.CapturesInput() {
		t.Fatal("Esc failed to release search focus")
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if !model.details || model.CapturesInput() {
		t.Fatal("focused details trapped global pane keys")
	}
	model.Update(key("esc"))
	if model.details || model.CapturesInput() {
		t.Fatal("Esc failed to return from details to unit list")
	}
}

func TestChangedInspectionGenerationInvalidatesExistingConfirmation(t *testing.T) {
	t.Parallel()
	model, sdk := serviceModel(t)
	action := v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP
	inspectSelected(t, model, sdk, inspection(":1.110", action))
	confirmAction(t, model, sdk, action, ":1.110")
	model.inspection.Reference.ManagerGeneration = ":1.111"
	if command := model.submitConfirmed(); command != nil || len(sdk.executions) != 0 {
		t.Fatal("confirmation executed after its inspected generation changed")
	}
	if model.inspection != nil || model.confirm != nil || !strings.Contains(model.notice, "stale") {
		t.Fatal("stale confirmation retained reusable native authority")
	}
}

func TestLeavingPaneCancelsAndRetainsUnknownOutcome(t *testing.T) {
	t.Parallel()
	model, sdk := serviceModel(t)
	action := v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RESTART
	inspectSelected(t, model, sdk, inspection(":1.120", action))
	confirmAction(t, model, sdk, action, ":1.120")
	target := copyReference(model.confirm.target)
	sdk.execution = &v1.ServiceControlExecuteResult{
		Target: target, Action: action,
		Submission: v1.ServiceControlSubmission_SERVICE_CONTROL_SUBMISSION_SUBMITTED,
		Outcome:    v1.ServiceControlOutcome_SERVICE_CONTROL_OUTCOME_SUCCEEDED,
		Job:        "/org/freedesktop/systemd1/job/105", NativeResult: "done",
	}
	command := model.submitConfirmed()
	if command == nil {
		t.Fatal("confirmed operation produced no command")
	}
	ctx := model.ctx
	model.Close()
	if ctx.Err() == nil || model.executing || model.confirm != nil || model.inspection != nil {
		t.Fatal("leaving pane failed to cancel work and consume confirmation authority")
	}
	model.Bind(nil)
	if model.execution == nil || !errors.Is(model.execution.err, context.Canceled) {
		t.Fatal("disconnect discarded uncertain native operation evidence")
	}
	// A command can still deliver its old response after cancellation; it must not overwrite uncertainty.
	model.Update(command())
	text := strings.Join(model.executionLines(), "\n")
	if !strings.Contains(text, "Outcome: unknown") || !strings.Contains(text, "operator@production.example:2222") ||
		strings.Contains(text, "Outcome: succeeded") {
		t.Fatalf("late old-view result overwrote disconnected operation evidence: %s", text)
	}
}
