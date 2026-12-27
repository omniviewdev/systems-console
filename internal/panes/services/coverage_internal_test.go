package services

import (
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/omniviewdev/systems-console/internal/pane"
)

// TestMappedServiceRecordsBecomeRows ties pane.RecordViews to the real row builder.
func TestMappedServiceRecordsBecomeRows(t *testing.T) {
	t.Parallel()
	for name, view := range pane.RecordViews() {
		if view.Pane != pane.Services {
			continue
		}
		record := &v1.Record{Id: "fixture.service"}
		message := record.ProtoReflect()
		field := message.Descriptor().Fields().ByName(protoreflect.Name(name))
		message.Set(field, message.NewField(field))
		switch name {
		case "service":
			record.GetService().Name = "fixture.service"
		case "service_unit":
			record.GetServiceUnit().Name = "fixture.service"
		}
		var rows serviceRows
		rows.reset([]*v1.Record{record})
		if len(rows.records) != 1 {
			t.Errorf("Record.%s is mapped to Services but does not become a row", name)
		}
	}
}
