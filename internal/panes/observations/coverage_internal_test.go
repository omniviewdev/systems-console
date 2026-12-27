package observations

import (
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/omniviewdev/systems-console/internal/pane"
)

func recordWith(t *testing.T, alternative string) *v1.Record {
	t.Helper()
	record := &v1.Record{Id: "fixture"}
	message := record.ProtoReflect()
	field := message.Descriptor().Fields().ByName(protoreflect.Name(alternative))
	if field == nil {
		t.Fatalf("Record has no alternative %q", alternative)
	}
	message.Set(field, message.NewField(field))
	return record
}

// TestMappedObservationRecordsAreAcceptedByTheNamedDestination ties pane.RecordViews to behavior:
// a mapped alternative must be accepted by a subview of its destination, or be a joined detail record.
func TestMappedObservationRecordsAreAcceptedByTheNamedDestination(t *testing.T) {
	t.Parallel()
	for name, view := range pane.RecordViews() {
		views := destinationViews(view.Pane)
		if len(views) == 0 {
			continue
		}
		record := recordWith(t, name)
		accepted := record.GetDiskDetails() != nil || record.GetInterfaceDetails() != nil
		for _, subview := range views {
			accepted = accepted || matchesPayload(subview.mode, record)
		}
		if !accepted {
			t.Errorf("Record.%s is mapped to %s but none of its subviews accepts it", name, view.Pane)
		}
	}
}
