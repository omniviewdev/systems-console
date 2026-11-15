package services

import (
	"context"
	"strings"
	"testing"
	"time"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
)

func serviceBatch(kind v1.EventKind, sequence uint64, records ...*v1.Record) *v1.Batch {
	return &v1.Batch{
		Kind: kind, Sequence: sequence, InstanceId: "broker-1", SourceGeneration: "service-source-1",
		SyncState: v1.SyncState_SYNCHRONIZED, Records: records,
		Metadata: &v1.Metadata{Source: sourceSystemdSystemBus, ObservedUnixNano: time.Now().UnixNano()},
	}
}

func deliverBatch(model *Model, batch *v1.Batch) {
	model.Update(watchBatchMsg{stamp: model.stamp(), watch: model.watch, batch: batch})
}

func TestCommittedSnapshotsAndDeltasPreserveNativeSelection(t *testing.T) {
	t.Parallel()
	model, _ := serviceModel(t)
	cached := model.table.Selected()
	deliverBatch(model, serviceBatch(v1.EventKind_SNAPSHOT_START, 10))
	deliverBatch(model, serviceBatch(v1.EventKind_SNAPSHOT, 10, serviceRecord("beta.service", 81)))
	if model.rows.Len() != 1 || model.table.Selected() != cached || model.live {
		t.Fatal("incomplete snapshot replaced committed rows or claimed current coverage")
	}
	deliverBatch(model, serviceBatch(v1.EventKind_SNAPSHOT_END, 10))
	if model.selected().native.GetName() != "beta.service" || !model.live || model.sequence != 10 {
		t.Fatal("complete baseline was not committed")
	}
	stable := model.table.Selected()
	deliverBatch(model, serviceBatch(v1.EventKind_CREATE, 11, serviceRecord("alpha.service", 90)))
	if model.rows.Len() != 2 || model.table.Selected() != stable ||
		model.selected().native.GetName() != "beta.service" {
		t.Fatal("insertion changed selection by row number")
	}
	deliverBatch(model, serviceBatch(v1.EventKind_UPDATE, 12, serviceRecord("beta.service", 982)))
	if model.table.Selected() != stable || model.selected().native.GetMainPid() != 982 {
		t.Fatal("PID change replaced native unit identity")
	}
	model.rows.filter("running")
	model.table.Sync(&model.rows)
	if model.rows.Len() != 2 || model.table.Selected() != stable {
		t.Fatal("loaded-state filtering lost stable selected unit")
	}
	model.rows.filter("beta")
	model.table.Sync(&model.rows)
	if model.rows.Len() != 1 || len(model.rows.records) != 2 || model.table.Selected() != stable {
		t.Fatal("loaded filter changed source coverage instead of visible indices")
	}
}

func TestGapRetainsCachedRowsAndInvalidatesConfirmation(t *testing.T) {
	t.Parallel()
	model, sdk := serviceModel(t)
	deliverBatch(model, serviceBatch(v1.EventKind_SNAPSHOT_START, 20))
	deliverBatch(model, serviceBatch(v1.EventKind_SNAPSHOT, 20, serviceRecord("alpha.service", 72)))
	deliverBatch(model, serviceBatch(v1.EventKind_SNAPSHOT_END, 20))
	action := v1.ServiceControlAction_SERVICE_CONTROL_ACTION_STOP
	inspectSelected(t, model, sdk, inspection(":1.80", action))
	confirmAction(t, model, sdk, action, ":1.80")
	oldWatch, current, stable := model.watch, model.stamp(), model.table.Selected()
	gap := serviceBatch(v1.EventKind_GAP, 21)
	gap.SyncState, gap.Lost = v1.SyncState_GAP_DETECTED, 4
	_, resync := model.Update(watchBatchMsg{stamp: current, watch: oldWatch, batch: gap})
	if resync == nil || model.watch == oldWatch || !model.gap || model.live || model.lost != 4 {
		t.Fatal("gap did not request a fresh baseline with explicit continuity loss")
	}
	if model.table.Selected() != stable || model.confirm != nil || model.inspection != nil {
		t.Fatal("gap removed useful cached rows or retained control authority")
	}
	model.Update(
		watchBatchMsg{
			stamp: current,
			watch: oldWatch,
			batch: serviceBatch(v1.EventKind_DELETE, 21, &v1.Record{Id: "alpha.service"}),
		},
	)
	if model.rows.Len() != 1 || model.table.Selected() != stable {
		t.Fatal("abandoned watch changed the replacement view")
	}
	deliverBatch(model, serviceBatch(v1.EventKind_SNAPSHOT_START, 1))
	deliverBatch(model, serviceBatch(v1.EventKind_SNAPSHOT, 1, serviceRecord("alpha.service", 73)))
	deliverBatch(model, serviceBatch(v1.EventKind_SNAPSHOT_END, 1))
	if !model.live || !model.gap || model.confirm != nil ||
		!strings.Contains(model.observationLine(), "does not restore lost history") {
		t.Fatal("resync falsely restored lost history or confirmation authority")
	}
}

func TestUnsupportedObservationAndControlRemainUnavailable(t *testing.T) {
	t.Parallel()
	model, sdk := serviceModel(t)
	model.live = false
	model.Update(watchOpenedMsg{
		stamp: model.stamp(), watch: model.watch,
		err: &client.Error{Code: v1.Code_UNSUPPORTED, Message: "native service manager is unavailable on this OS"},
	})
	if model.live || !strings.Contains(model.status, "UNSUPPORTED") || !strings.Contains(model.status, "unavailable") {
		t.Fatal("unsupported service provider became an empty healthy observation")
	}
	sdk.inspectErr = &client.Error{
		Code:    v1.Code_UNSUPPORTED,
		Message: "only systemd system-manager control is implemented",
	}
	command := model.beginInspect(v1.ServiceControlAction_SERVICE_CONTROL_ACTION_UNSPECIFIED)
	model.Update(command())
	if model.inspection != nil || model.confirm != nil || !strings.Contains(model.notice, "UNSUPPORTED") {
		t.Fatal("unsupported typed inspection enabled control")
	}
	unknown := serviceRecord("unknown.service", 0)
	unknown.GetService().Scope = ""
	model.rows.reset([]*v1.Record{unknown})
	model.rows.filter("")
	model.table.Sync(&model.rows)
	if inspectCommand := model.beginInspect(
		v1.ServiceControlAction_SERVICE_CONTROL_ACTION_UNSPECIFIED,
	); inspectCommand != nil {
		t.Fatal("missing native scope acquired source-derived control authority")
	}
}

func TestLaunchdScopesKeepNativeIdentityAndObservationOnly(t *testing.T) {
	t.Parallel()
	model, sdk := serviceModel(t)
	model.metadata = &v1.Metadata{
		Source: sourceDarwinLaunchd, Partial: true, EnumerationComplete: new(false),
		ObservedUnixNano: time.Now().UnixNano(),
	}
	records := make([]*v1.Record, 0, 2)
	for _, scope := range []string{"system", "user/501"} {
		records = append(records, &v1.Record{
			Id: scope + "/com.example.shared",
			Value: &v1.Record_Service{Service: &v1.Service{
				Name: "com.example.shared", Manager: managerLaunchd, Scope: scope,
				LoadState: "loaded", ActiveState: "running", MainPid: 123, SubState: "last-exit-status=0",
			}},
		})
	}
	model.rows.reset(records)
	model.rows.filter("")
	model.syncNativeTable()
	model.table.Sync(&model.rows)
	if model.rows.Len() != 2 || model.rows.Key(0) == model.rows.Key(1) {
		t.Fatal("identical launchd labels in different native scopes lost identity")
	}
	cells := make([]string, 4)
	model.rows.Cells(1, cells)
	if cells[0] != "com.example.shared" || cells[1] != "running" || cells[2] != "user/501" || cells[3] != "123" {
		t.Fatalf("launchd label/scope/state/PID changed into systemd facts: %v", cells)
	}
	model.table.SetIndex(1, &model.rows)
	selected := model.table.Selected()
	model.rows.reset([]*v1.Record{records[1], records[0]})
	model.rows.filter("user/501")
	model.table.Sync(&model.rows)
	if model.rows.Len() != 1 || model.table.Selected() != selected || model.selected().scope != "user/501" {
		t.Fatal("native launchd scope filtering or replacement changed selected identity")
	}
	if command := model.beginInspect(v1.ServiceControlAction_SERVICE_CONTROL_ACTION_UNSPECIFIED); command != nil {
		t.Fatal("launchd received-details view requested unsupported service control inspection")
	}
	if command := model.requestAction(v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RESTART); command != nil {
		t.Fatal("launchd observation created a service action")
	}
	if len(sdk.inspections) != 0 || len(sdk.executions) != 0 || model.confirm != nil {
		t.Fatal("launchd observation acquired systemd control authority")
	}
	content := model.View().Content
	if !strings.Contains(content, "com.example.shared") || !strings.Contains(content, "user/501") ||
		!strings.Contains(content, "control not implemented") || strings.Contains(content, "Restart") ||
		strings.Contains(content, "Requires") || strings.Contains(content, "systemd") {
		t.Fatal("launchd view hid native identity or exposed systemd semantics")
	}
	for _, binding := range model.Help() {
		if strings.Contains(binding.Keys, "s/x/r/l") {
			t.Fatal("launchd help advertised unimplemented service controls")
		}
	}
	unknown := records[0].GetService()
	unknown.Scope = ""
	var rows serviceRows
	rows.reset(records[:1])
	if rows.records[0].scope != "" {
		t.Fatal("launchd scope was guessed from record ID or source")
	}
	native := serviceRecord("alpha.service", 72)
	native.GetService().Scope = "user/777"
	rows.reset([]*v1.Record{native})
	if rows.records[0].scope != "user/777" {
		t.Fatal("an authoritative native scope changed")
	}
}

func TestNativeResultSeparatesSubmissionJobAndOutcome(t *testing.T) {
	t.Parallel()
	model, _ := serviceModel(t)
	target := inspection(":1.90").GetReference()
	model.execution = &executionReport{
		target: target, action: v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RESTART, host: model.host,
		result: &v1.ServiceControlExecuteResult{
			Target: copyReference(target), Action: v1.ServiceControlAction_SERVICE_CONTROL_ACTION_RESTART,
			Submission: v1.ServiceControlSubmission_SERVICE_CONTROL_SUBMISSION_SUBMITTED,
			Outcome:    v1.ServiceControlOutcome_SERVICE_CONTROL_OUTCOME_FAILED,
			Job:        "/org/freedesktop/systemd1/job/102", NativeResult: "dependency",
			After:       &v1.ServiceControlInspectResult{Reference: copyReference(target), ActiveState: new("failed")},
			Limitations: []string{"Native job failed after dependency work; side effects are not rolled back"},
		},
	}
	text := strings.Join(model.executionLines(), "\n")
	for _, required := range []string{"Submission: submitted", "queued is not completed", "Outcome: failed", "job/102", "Native result: dependency", "Post-operation state: unknown / failed / unknown", "not rolled back"} {
		if !strings.Contains(text, required) {
			t.Fatalf("native result lost %q: %s", required, text)
		}
	}
	if strings.Contains(text, "Outcome: succeeded") || model.inspection != nil {
		t.Fatal("failed job or post-operation state enabled successful/reusable control authority")
	}
}

func TestPolicyAndTransportFailuresKeepDistinctSubmissionEvidence(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		name string
		err  error
		want string
	}{
		{name: "policy", err: &client.Error{Code: v1.Code_POLICY_DENIED, Message: "exact unit action not granted"}, want: "Submission: not submitted"},
		{name: "transport", err: &client.Error{Code: v1.Code_TRANSPORT, Message: "SSH disconnected after request"}, want: "Submission: unknown; native effects may have occurred"},
		{name: "cancel", err: context.Canceled, want: "Submission: unknown; native effects may have occurred"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()
			text := strings.Join(errorResultLines(scenario.err), "\n")
			if !strings.Contains(text, scenario.want) || !strings.Contains(text, "Outcome: unknown") ||
				!strings.Contains(text, "no automatic retry") {
				t.Fatalf("failure hid submission/outcome uncertainty: %s", text)
			}
		})
	}
}

func TestKnownNativeChangeRefreshesButNeverResubmits(t *testing.T) {
	t.Parallel()
	model, sdk := serviceModel(t)
	action := v1.ServiceControlAction_SERVICE_CONTROL_ACTION_START
	inspectSelected(t, model, sdk, inspection(":1.100", action))
	confirmAction(t, model, sdk, action, ":1.100")
	sdk.execution = &v1.ServiceControlExecuteResult{
		Target: copyReference(model.confirm.target), Action: action,
		Submission: v1.ServiceControlSubmission_SERVICE_CONTROL_SUBMISSION_SUBMITTED,
		Outcome:    v1.ServiceControlOutcome_SERVICE_CONTROL_OUTCOME_SUCCEEDED,
		Job:        "/org/freedesktop/systemd1/job/103", NativeResult: "done",
	}
	oldWatch := model.watch
	_, refresh := model.Update(model.submitConfirmed()())
	if refresh == nil || model.watch == oldWatch || len(sdk.executions) != 1 || model.executing {
		t.Fatal("known native change did not request a distinct read-only refresh")
	}
	if model.inspection != nil || model.confirm != nil ||
		!strings.Contains(strings.Join(model.executionLines(), "\n"), "Outcome: succeeded") {
		t.Fatal("refresh erased actual native outcome or reused action authority")
	}
	queued := &v1.ServiceControlExecuteResult{
		Submission: v1.ServiceControlSubmission_SERVICE_CONTROL_SUBMISSION_SUBMITTED,
		Outcome:    v1.ServiceControlOutcome_SERVICE_CONTROL_OUTCOME_UNKNOWN, Job: "/job/104",
	}
	if knownChange(queued) {
		t.Fatal("queued native job was treated as known completed change")
	}
}

func TestPartialCoverageUnknownPIDAndFreshnessRemainExplicit(t *testing.T) {
	t.Parallel()
	model, _ := serviceModel(t)
	model.metadata.Partial = true
	model.metadata.Limitations = []string{"Some MainPID properties were unavailable"}
	model.rows.reset([]*v1.Record{serviceRecord("alpha.service", 0)})
	model.rows.filter("")
	model.table.Sync(&model.rows)
	cells := make([]string, 4)
	model.rows.Cells(0, cells)
	if cells[3] != "unknown" || !strings.Contains(model.observationLine(), "partial yes") ||
		!strings.Contains(model.coverage(), "unloaded") {
		t.Fatal("partial properties became healthy PID zero or all-unit coverage")
	}
	if enumerationText(model.metadata) != "enumeration completeness unknown" {
		t.Fatal("absent native enumeration evidence became completeness")
	}
	now := time.Now()
	if observationAge(0, now) != "unknown" ||
		!strings.Contains(observationAge(now.Add(time.Second).UnixNano(), now), "clock skew") {
		t.Fatal("unknown/future timestamp became healthy freshness")
	}
	model.rows.records[0].native.Description = "untrusted\x1b[31m\nname"
	model.details = true
	if strings.Contains(model.View().Content, "\x1b") {
		t.Fatal("remote description reached terminal escape processing")
	}
}
