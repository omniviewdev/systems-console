package pane_test

import (
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/pane"
)

// ignoredRecords lists Record.value alternatives the console deliberately does not present.
// Each needs a reason that says what the operator sees instead.
func ignoredRecords() map[string]string {
	return map[string]string{
		"trace": "the console starts no tracing; Diagnostics > Trace lists tracing availability from capability records only",
	}
}

// TestEveryRecordAlternativeHasAConsoleViewOrAReasonToIgnoreIt makes a new broker record type fail
// the build until someone decides how the console presents it.
func TestEveryRecordAlternativeHasAConsoleViewOrAReasonToIgnoreIt(t *testing.T) {
	t.Parallel()
	oneof := v1.File_api_proto_broker_v1_broker_proto.Messages().ByName("Record").Oneofs().ByName("value")
	if oneof == nil {
		t.Fatal("Record.value oneof not found in the Protobuf descriptor")
	}
	views, ignored := pane.RecordViews(), ignoredRecords()
	seen := make(map[string]bool, oneof.Fields().Len())
	for index := range oneof.Fields().Len() {
		name := string(oneof.Fields().Get(index).Name())
		seen[name] = true
		view, shown := views[name]
		reason, skipped := ignored[name]
		switch {
		case shown && skipped:
			t.Errorf("Record.%s is both mapped to a view and ignored", name)
		case !shown && !skipped:
			t.Errorf("Record.%s has no console view and no ignore-list entry with a reason", name)
		case shown && (view.View == "" || !view.Pane.Valid()):
			t.Errorf("Record.%s maps to an empty or invalid view %+v", name, view)
		case skipped && reason == "":
			t.Errorf("Record.%s is ignored without a reason", name)
		}
	}
	for name := range views {
		if !seen[name] {
			t.Errorf("view mapping %q names no Record.value alternative", name)
		}
	}
	for name := range ignored {
		if !seen[name] {
			t.Errorf("ignore entry %q names no Record.value alternative", name)
		}
	}
}
