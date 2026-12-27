package observations

import (
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/hostile"
	"github.com/omniviewdev/systems-console/internal/pane"
)

type hostileFixture struct {
	context *v1.Batch
	disk    *v1.DiskDetails
	link    *v1.InterfaceDetails
	devices deviceDetails
}

func newHostileFixture(text string) *hostileFixture {
	fixture := &hostileFixture{
		context: &v1.Batch{Metadata: &v1.Metadata{}, InstanceId: text, SourceGeneration: text, SourceType: text},
		disk:    &v1.DiskDetails{}, link: &v1.InterfaceDetails{},
	}
	hostile.Fill(fixture.context.GetMetadata(), text)
	fixture.context.Metadata.Limitations = []string{text}
	hostile.Fill(fixture.disk, text)
	hostile.Fill(fixture.link, text)
	fixture.devices = deviceDetails{
		state: deviceLoaded, disks: map[string]*v1.DiskDetails{}, links: map[string]*v1.InterfaceDetails{},
	}
	return fixture
}

func recordsFor(text string, mode rowMode) []*v1.Record {
	var records []*v1.Record
	for _, alternative := range hostile.Alternatives(&v1.Record{Id: "r"}, "value", text) {
		if record, ok := alternative.(*v1.Record); ok && matchesPayload(mode, record) {
			record.Id = "r"
			records = append(records, record)
		}
	}
	return records
}

// widths covers a compact terminal, where cells are clipped hard, and a normal one.
func widths() []int { return []int{12, 120} }

func renderRows(t *testing.T, model *Model, label string) {
	t.Helper()
	for row := range model.rows.Len() {
		model.table.SetIndex(row, &model.rows)
		if leak, found := hostile.Leak(model.View().Content); found {
			t.Errorf("%s row %d leaked %s", label, row, leak)
			return
		}
	}
}

// TestHostileRemoteTextNeverReachesTheTerminal fills every string of every record type this package
// can present, and of the batch context and device details, with hostile text, then renders every
// subview in list, detail and diagnostic form.
func TestHostileRemoteTextNeverReachesTheTerminal(t *testing.T) {
	t.Parallel()
	for index, text := range hostile.Text() {
		fixture := newHostileFixture(text)
		for _, destination := range []pane.ID{pane.Overview, pane.Network, pane.Identity, pane.Capabilities, pane.Diagnostics} {
			for active, view := range destinationViews(destination) {
				records := recordsFor(text, view.mode)
				if len(records) == 0 {
					continue
				}
				model := PresentForTest(destination, active, records, fixture.context)
				model.status, model.schemaProbe = text, text
				for _, record := range records {
					fixture.devices.disks[record.GetDisk().GetName()] = fixture.disk
					fixture.devices.links[linkKey(record.GetInterface().GetIndex(), record.GetInterface().GetName())] = fixture.link
				}
				model.devices = fixture.devices
				for _, mode := range []string{"list", "details", "diagnostics"} {
					model.details, model.detailDiagnostics = mode != "list", mode == "diagnostics"
					model.Resize(120, 40)
					renderRows(
						t,
						model,
						destination.String()+"/"+view.name+" "+mode+" variant "+string(rune('0'+index)),
					)
				}
			}
		}
	}
}

func emptyModels(text string) map[string]*Model {
	models := make(map[string]*Model)
	for _, destination := range []pane.ID{pane.Overview, pane.Network, pane.Identity, pane.Capabilities, pane.Diagnostics} {
		for active, view := range destinationViews(destination) {
			model := PresentForTest(destination, active, nil, nil)
			model.status, model.schemaProbe = text, text
			models[destination.String()+"/"+view.name] = model
		}
	}
	return models
}

// The empty state names the status line and the schema probe, both remote-controlled.
func TestHostileEmptyStateNeverReachesTheTerminal(t *testing.T) {
	t.Parallel()
	for _, text := range hostile.Text() {
		for name, model := range emptyModels(text) {
			for _, width := range widths() {
				model.Resize(width, 40)
				for _, details := range []bool{false, true} {
					model.details = details
					if leak, found := hostile.Leak(model.View().Content); found {
						t.Errorf("%s empty width %d details=%v leaked %s", name, width, details, leak)
					}
				}
			}
		}
	}
}
