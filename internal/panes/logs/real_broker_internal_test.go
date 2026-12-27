package logs

import (
	"context"
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/brokertest"
	"github.com/omniviewdev/systems-console/internal/ui"
)

// The real broker reports history limits only in its capability record. This runs the pinned broker
// with the log grant and drives discovery and history through the view's own commands.
func TestHistoryWorksAgainstTheRealBroker(t *testing.T) {
	t.Parallel()
	broker := brokertest.Start(t, &client.LocalOptions{AllowLogs: true})
	model := New(ui.NewTheme(true, true))
	model.Resize(100, 30)
	model.broker, model.granted = broker, true
	var cancel context.CancelFunc
	model.ctx, cancel = context.WithCancel(t.Context())
	t.Cleanup(cancel)

	message, _ := model.discover()().(Msg)
	model.Update(message)
	if model.failure != "" || model.phase != phaseSources {
		t.Fatalf("discovery failed: %q (phase %d)", model.failure, model.phase)
	}
	index := -1
	for position, source := range model.rows.sources {
		if source.GetKind() == v1.LogSourceKind_LOG_SOURCE_KIND_JOURNAL && followable(source) {
			index = position
		}
	}
	if index < 0 {
		t.Skip("this host exposes no readable journal source")
	}
	model.table.SetIndex(index, &model.rows)
	if model.limits.GetMaxHistoryEntries() == 0 {
		t.Fatalf("history limits were not read from the capability record: %+v", model.limits)
	}
	command := model.history()
	if command == nil {
		t.Fatalf("history refused: %s", model.status)
	}
	message, _ = command().(Msg)
	model.Update(message)
	if model.failure != "" || model.phase != phaseHistory ||
		model.status != "History sample · not a replay checkpoint" {
		t.Fatalf("history failed: failure=%q phase=%d status=%q", model.failure, model.phase, model.status)
	}
}
