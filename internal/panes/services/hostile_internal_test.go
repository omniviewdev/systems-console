package services

import (
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/hostile"
)

// TestHostileRemoteTextNeverReachesTheTerminal fills every string of every service-related record and
// typed result with hostile text and renders each reachable view.
func TestHostileRemoteTextNeverReachesTheTerminal(t *testing.T) {
	t.Parallel()
	for index, text := range hostile.Text() {
		records := make([]*v1.Record, 0, 2)
		for _, alternative := range []string{"service", "service_unit"} {
			template := &v1.Record{Id: "x.service"}
			record, _ := hostile.Alternatives(template, "value", text)[alternative].(*v1.Record)
			record.Id = "x.service"
			records = append(records, record)
		}
		for _, record := range records {
			renderServiceModes(t, record, text, index)
		}
	}
}

func hostileServiceModel(t *testing.T, record *v1.Record, text string) (*Model, *v1.ServiceControlRef) {
	t.Helper()
	model, _ := serviceModel(t)
	model.rows.reset([]*v1.Record{record})
	model.rows.filter("")
	model.table.Sync(&model.rows)
	model.unitMode = record.GetServiceUnit() != nil
	model.syncNativeTable()
	model.metadata = &v1.Metadata{}
	hostile.Fill(model.metadata, text)
	model.status, model.notice, model.observationErr = text, text, text

	result := &v1.ServiceControlInspectResult{Reference: &v1.ServiceControlRef{}}
	hostile.Fill(result, text)
	model.inspection, model.inspectionKey = result, model.table.Selected()
	execution := &v1.ServiceControlExecuteResult{Target: &v1.ServiceControlRef{}}
	hostile.Fill(execution, text)
	model.execution = &executionReport{target: execution.GetTarget(), result: execution, host: text}
	key, current := model.table.Selected(), model.stamp()
	model.aux.key = key
	details, snapshot := &v1.ServiceUnitDetails{}, &v1.ServiceProcessesSnapshot{}
	hostile.Fill(details, text)
	hostile.Fill(snapshot, text)
	model.unitDetailArrived(&unitDetailMsg{stamp: current, id: model.auxID, key: key, details: details})
	model.processesArrived(&processesMsg{
		stamp: current, id: model.auxID, key: key, snapshot: snapshot, fingerprint: rowFingerprint(model.selected()),
	})
	return model, execution.GetTarget()
}

func renderServiceModes(t *testing.T, record *v1.Record, text string, index int) {
	t.Helper()
	model, target := hostileServiceModel(t, record, text)
	key, current := model.table.Selected(), model.stamp()
	failed := &processesMsg{stamp: current, id: model.auxID, key: key, err: &clientError{text}}
	failedUnit := &unitDetailMsg{stamp: current, id: model.auxID, key: key, err: &clientError{text}}
	for _, mode := range []string{"list", "details", "diagnostics", "confirm", "failure", "unit failure"} {
		model.details, model.diagnostics, model.confirm = mode == "details", mode == "diagnostics", nil
		switch mode {
		case "confirm":
			model.confirm = &confirmation{target: target, host: text, hostID: text}
		case "failure":
			model.processesArrived(failed)
		case "unit failure":
			model.details = true
			model.unitDetailArrived(failedUnit)
		}
		if leak, found := hostile.Leak(model.View().Content); found {
			t.Errorf("variant %d %s mode %q leaked %s", index, kindOf(record), mode, leak)
		}
	}
}

func kindOf(record *v1.Record) string {
	if record.GetServiceUnit() != nil {
		return "service_unit"
	}
	return "service"
}

type clientError struct{ text string }

func (err *clientError) Error() string { return err.text }
