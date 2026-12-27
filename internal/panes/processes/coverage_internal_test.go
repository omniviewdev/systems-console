package processes

import (
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/pane"
)

// TestMappedProcessRecordsEnterTheForest ties pane.RecordViews to the real forest builder.
func TestMappedProcessRecordsEnterTheForest(t *testing.T) {
	t.Parallel()
	for name, view := range pane.RecordViews() {
		if view.Pane != pane.Processes {
			continue
		}
		record := &v1.Record{Id: "fixture", Value: &v1.Record_Process{Process: &v1.Process{}}}
		if name != "process" {
			t.Fatalf("unexpected Processes alternative %q", name)
		}
		if BuildForest([]*v1.Record{record}).Len() != 1 {
			t.Errorf("Record.%s is mapped to Processes but does not enter the forest", name)
		}
	}
}
