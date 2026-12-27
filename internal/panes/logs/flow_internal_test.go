package logs

import (
	"context"
	"errors"
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/ui"
)

type fakeBroker struct {
	capability *v1.LogLimits
	history    *v1.LogHistoryResult
	requests   []*v1.LogHistoryRequest
}

func (broker *fakeBroker) Call(_ context.Context, request *v1.Request) (*v1.Batch, error) {
	if request.GetProbe() != "capabilities" || request.GetId() != logProbeID || broker.capability == nil {
		return nil, errors.New("no capability")
	}
	return &v1.Batch{Records: []*v1.Record{{Id: logProbeID, Value: &v1.Record_Capability{
		Capability: &v1.Capability{LogLimits: broker.capability},
	}}}}, nil
}

func (*fakeBroker) LogSources(context.Context) (*v1.LogSourcesResult, error) {
	return &v1.LogSourcesResult{
		Sources: []*v1.LogSource{{
			Id: "journal", Kind: v1.LogSourceKind_LOG_SOURCE_KIND_JOURNAL,
			Status: v1.CapabilityStatus_AVAILABLE,
		}},
		Limits: &v1.LogLimits{}, // the real broker leaves every history limit zero here
	}, nil
}

func (broker *fakeBroker) LogHistory(_ context.Context, request *v1.LogHistoryRequest) (*v1.LogHistoryResult, error) {
	broker.requests = append(broker.requests, request)
	return broker.history, nil
}

func (*fakeBroker) LogSubscribe(ctx context.Context, _ *v1.LogSubscribeRequest) (*client.LogSubscription, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func discovered(t *testing.T, broker *fakeBroker) *Model {
	t.Helper()
	model := New(ui.NewTheme(true, true))
	model.Resize(100, 30)
	model.broker, model.granted = broker, true
	model.ctx, model.cancel = context.WithCancel(t.Context())
	t.Cleanup(model.cancel)
	command := model.discover()
	message, _ := command().(Msg)
	model.Update(message)
	return model
}

// The broker puts history limits only in the capability record. The sources result carries zeros.
func TestHistoryReadsLimitsFromTheCapabilityRecord(t *testing.T) {
	t.Parallel()
	broker := &fakeBroker{
		capability: &v1.LogLimits{MaxHistoryEntries: 1000, MaxHistoryWindowMs: 3_600_000},
		history:    &v1.LogHistoryResult{},
	}
	model := discovered(t, broker)
	command := model.history()
	if command == nil {
		t.Fatalf("history refused: %s", model.status)
	}
	message, _ := command().(Msg)
	model.Update(message)
	if len(broker.requests) != 1 || broker.requests[0].GetMaxEntries() != historyEntries {
		t.Fatalf("history request = %v", broker.requests)
	}
}

func TestHistoryWithoutCapabilityLimitsIsUnknownNotUnsupported(t *testing.T) {
	t.Parallel()
	model := discovered(t, &fakeBroker{})
	if command := model.history(); command != nil {
		t.Fatal("history ran without known limits")
	}
	if model.status != "History limits unknown: the log capability record was unavailable" {
		t.Fatalf("status = %q", model.status)
	}
}

func TestOversizedHistoryIsClipped(t *testing.T) {
	t.Parallel()
	entries := make([]*v1.LogEntry, maxEntries*3)
	for index := range entries {
		entries[index] = &v1.LogEntry{Message: "m"}
	}
	model := New(ui.NewTheme(true, true))
	model.historyArrived(historyResult{result: &v1.LogHistoryResult{Entries: entries}})
	if len(model.entries) != maxEntries || !model.truncated {
		t.Fatalf("kept %d entries, truncated=%v", len(model.entries), model.truncated)
	}
}

// follow's goroutine must not read model.ctx, which Bind rewrites on the UI goroutine.
func TestFollowDoesNotReadModelContextFromItsGoroutine(t *testing.T) {
	t.Parallel()
	model := discovered(t, &fakeBroker{})
	command := model.follow()
	done := make(chan struct{})
	go func() {
		defer close(done)
		command()
	}()
	original := model.cancel
	model.ctx, model.cancel = context.WithCancel(t.Context()) // what Bind does
	original()
	<-done
}
