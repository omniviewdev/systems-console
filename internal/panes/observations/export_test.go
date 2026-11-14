package observations

import (
	"context"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

// CPUFractionForTest exposes the counter-delta calculation only to external tests.
func CPUFractionForTest(before, after *v1.CPU) (float64, bool) { return cpuDelta(before, after) }

// OptionalLoadForTest preserves the wire-presence distinction in external tests.
func OptionalLoadForTest(host *v1.Host, field string) string {
	return optionalLoad(host, protoreflect.Name(field))
}

// OptionalRSSForTest preserves the wire-presence distinction in external tests.
func OptionalRSSForTest(diagnostics *v1.Diagnostics) string {
	return optionalDiagnostic(diagnostics, "rss_bytes", true)
}

// SnapshotForTest exercises the same bounded SDK view used by real subscriptions.
func SnapshotForTest(batches []*v1.Batch) ([]*v1.Record, error) {
	view := &boundedView{}
	for _, batch := range batches {
		if err := view.apply(batch); err != nil {
			records, _, _, _ := view.state.Snapshot()
			return records, err
		}
	}
	records, _, _, _ := view.state.Snapshot()
	return records, nil
}

// RowKeyForTest exposes the native identity encoder only to external tests.
func RowKeyForTest(probe, resource, child string) string {
	key := rowKey{probe: probe, resource: resource, child: child}
	return key.encode()
}

// PresentForTest renders typed fixtures without a client or replacement backend.
func PresentForTest(destination pane.ID, subview int, records []*v1.Record, batchContext *v1.Batch) *Model {
	model := New(ui.NewTheme(true, true), destination)
	model.active = subview
	model.metadata = batchContext
	model.status = "Committed fixture"
	model.resetTable()
	model.Resize(120, 24)
	model.rebuild(records)
	return model
}

// SupersededResultForTest simulates returning to the same destination after cancellation.
func SupersededResultForTest(model *Model, batch *v1.Batch, changeSession bool) tea.Msg {
	model.bound = true
	stamp := model.stamp()
	if changeSession {
		model.sessionEpoch++
	} else {
		model.stop()
	}
	return receivedMsg{stamp: stamp, batch: batch}
}

// ObservedLossForTest exercises loss deduplication across repeated snapshot boundaries.
func ObservedLossForTest(batches []*v1.Batch) uint64 {
	model := New(ui.NewTheme(true, true), pane.Diagnostics)
	for _, batch := range batches {
		if committedKind(batch.GetKind()) || batch.GetKind() == v1.EventKind_GAP {
			model.observeLoss(batch)
		}
	}
	return model.lost
}

// OpenResultForTest attaches a real subscription's result to one model's epoch.
func OpenResultForTest(ctx context.Context, model *Model, stream *client.Subscription) tea.Msg {
	model.bound = true
	model.view = &boundedView{ctx: ctx}
	return openedMsg{stream: stream, stamp: model.stamp()}
}
