package pane_test

import (
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/omniviewdev/systems-console/internal/brokertest"
	"github.com/omniviewdev/systems-console/internal/pane"
)

// ignoredProbes lists advertised probes the console deliberately never reads.
func ignoredProbes() map[string]string {
	return map[string]string{
		"network.lifecycle": "the console has no tracing grant; Diagnostics > Trace shows availability only",
		"process.lifecycle": "the console has no tracing grant; Diagnostics > Trace shows availability only",
		"processes.icons":   "the console draws no process icons and never grants them",
	}
}

// ignoredBatchResults lists typed Batch results the console deliberately does not present.
func ignoredBatchResults() map[string]string {
	return map[string]string{
		"process_icons": "the console draws no process icons and never grants them",
	}
}

func requireCovered(
	t *testing.T,
	kind string,
	names []string,
	views map[string]pane.RecordView,
	ignored map[string]string,
) {
	t.Helper()
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		seen[name] = true
		view, shown := views[name]
		reason, skipped := ignored[name]
		switch {
		case shown && skipped:
			t.Errorf("%s %s is both mapped and ignored", kind, name)
		case !shown && !skipped:
			t.Errorf("%s %s has no console view and no ignore-list entry with a reason", kind, name)
		case shown && (view.View == "" || !view.Pane.Valid()):
			t.Errorf("%s %s maps to an empty or invalid view %+v", kind, name, view)
		case skipped && reason == "":
			t.Errorf("%s %s is ignored without a reason", kind, name)
		}
	}
	for name := range ignored {
		if !seen[name] {
			t.Errorf("ignore entry %s %q names nothing the broker advertises", kind, name)
		}
	}
}

func TestEveryBatchResultHasAConsoleViewOrAReasonToIgnoreIt(t *testing.T) {
	t.Parallel()
	var names []string
	fields := v1.File_api_proto_broker_v1_broker_proto.Messages().ByName("Batch").Fields()
	for index := range fields.Len() {
		field := fields.Get(index)
		if field.Kind() == protoreflect.MessageKind && field.Name() != "metadata" && field.Name() != "records" {
			names = append(names, string(field.Name()))
		}
	}
	requireCovered(t, "Batch result", names, pane.BatchResultViews(), ignoredBatchResults())
}

// TestEveryProbeTheBrokerAdvertisesHasAConsoleViewOrAReasonToIgnoreIt starts the real pinned broker
// with every optional grant and compares its capability list with the console's table.
func TestEveryProbeTheBrokerAdvertisesHasAConsoleViewOrAReasonToIgnoreIt(t *testing.T) {
	t.Parallel()
	broker := brokertest.Start(t, &client.LocalOptions{
		AllowProcessControl: true, AllowProcessDetail: true, AllowProcessInventory: true,
		AllowProcessIcons: true, AllowServiceProcesses: true, AllowLogs: true,
		AllowDeviceDetails: true, AllowDriveTopology: true, AllowEnclosureQueries: true,
	})
	batch, err := broker.Call(t.Context(), &v1.Request{Probe: "capabilities", Operation: v1.Operation_LIST})
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(batch.GetRecords()))
	for _, record := range batch.GetRecords() {
		names = append(names, record.GetCapability().GetDescriptor_().GetId())
	}
	if len(names) == 0 {
		t.Fatal("the broker advertised no probes")
	}
	// Optional ignore entries are only checked when the build advertises them, so the table may
	// name probes a platform does not register.
	ignored := ignoredProbes()
	for name := range ignored {
		found := false
		for _, advertised := range names {
			found = found || advertised == name
		}
		if !found {
			delete(ignored, name)
		}
	}
	requireCovered(t, "probe", names, pane.ProbeViews(), ignored)
}

// TestEveryOperationHasAConsoleUseOrAReasonToIgnoreIt enumerates the broker operations. The
// exhaustive switch makes a new operation fail lint and this test until it is classified.
func TestEveryOperationHasAConsoleUseOrAReasonToIgnoreIt(t *testing.T) {
	t.Parallel()
	values := v1.Operation(0).Descriptor().Values()
	for index := range values.Len() {
		operation := v1.Operation(values.Get(index).Number())
		switch operation {
		case v1.Operation_LIST, v1.Operation_GET, v1.Operation_WATCH, v1.Operation_EXECUTE, v1.Operation_HISTORY,
			v1.Operation_OPERATION_FILESYSTEM, v1.Operation_OPERATION_SERVICE_CONTROL,
			v1.Operation_OPERATION_FILESYSTEM_OBSERVE, v1.Operation_OPERATION_PACKAGE_MANAGEMENT,
			v1.Operation_OPERATION_PROCESS_DETAIL, v1.Operation_OPERATION_PROCESS_INVENTORY,
			v1.Operation_OPERATION_SERVICE_PROCESSES, v1.Operation_OPERATION_LOGS,
			v1.Operation_OPERATION_COLLECTION_POLICY:
			// Used by the panes named in pane.ProbeViews.
		case v1.Operation_OPERATION_PROCESS_ICONS:
			// Ignored: the console draws no process icons and never grants them.
		default:
			t.Errorf("operation %s is not classified", operation)
		}
	}
}
