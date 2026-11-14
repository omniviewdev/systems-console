package processes

import (
	"context"
	"errors"
	"io"
	"math"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
)

const processIntervalMS = 1000

type watchOpenedMsg struct {
	subscription *client.Subscription
	err          error
	stamp        messageStamp
}

type watchBatchMsg struct {
	batch        *v1.Batch
	subscription *client.Subscription
	err          error
	stamp        messageStamp
}

type disposedMsg struct {
	err   error
	stamp messageStamp
}

type clockMsg struct{ stamp messageStamp }

func openWatchCommand(ctx context.Context, broker *client.Client, stamp messageStamp) tea.Cmd {
	return func() tea.Msg {
		subscription, err := broker.Watch(ctx, &v1.Request{
			Probe: processProbeID, Operation: v1.Operation_WATCH,
			IntervalMs: processIntervalMS, Fields: []string{"cpu_cores"},
		})
		return watchOpenedMsg{stamp: stamp, subscription: subscription, err: err}
	}
}

func receiveCommand(ctx context.Context, subscription *client.Subscription, stamp messageStamp) tea.Cmd {
	return func() tea.Msg {
		batch, err := subscription.Recv(ctx)
		return watchBatchMsg{stamp: stamp, subscription: subscription, batch: batch, err: err}
	}
}

func disposeSubscription(subscription *client.Subscription, stamp messageStamp) tea.Cmd {
	if subscription == nil {
		return nil
	}
	return func() tea.Msg {
		return disposedMsg{stamp: stamp, err: subscription.Close()}
	}
}

func clockCommand(ctx context.Context, stamp messageStamp) tea.Cmd {
	return func() tea.Msg {
		timer := time.NewTimer(time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
			return clockMsg{stamp: stamp}
		}
	}
}

func (model *Model) watchOpened(message *watchOpenedMsg) tea.Cmd {
	if !model.valid(message.stamp) || message.stamp != model.watchStamp {
		return disposeSubscription(message.subscription, message.stamp)
	}
	if message.err != nil {
		model.loading, model.continuous = false, false
		model.watchStatus = "Watch unavailable: " + errorText(message.err) + "; r resync"
		return disposeSubscription(message.subscription, message.stamp)
	}
	model.subscription = message.subscription
	return receiveCommand(model.viewContext, message.subscription, message.stamp)
}

func (model *Model) watchBatch(message *watchBatchMsg) tea.Cmd {
	if !model.valid(message.stamp) || message.stamp != model.watchStamp {
		return disposeSubscription(message.subscription, message.stamp)
	}
	if message.err != nil {
		model.loading, model.continuous = false, false
		model.watchStatus = "Watch stopped; forest stale: " + errorText(message.err) + "; r resync"
		model.subscription = nil
		model.clearConfirmation()
		model.clearDetail()
		return disposeSubscription(message.subscription, message.stamp)
	}
	batch := message.batch
	if batch.GetLost() > 0 {
		model.lost += min(batch.GetLost(), math.MaxUint64-model.lost)
		return model.requireResync(message, "known loss="+strconv.FormatUint(batch.GetLost(), 10))
	}
	if err := model.sdkView.Apply(batch); err != nil {
		return model.requireResync(message, batch.GetKind().String()+": "+errorText(err))
	}
	model.applyWatchBatch(batch)
	return receiveCommand(model.viewContext, message.subscription, message.stamp)
}

func (model *Model) applyWatchBatch(batch *v1.Batch) {
	kind := batch.GetKind()
	if kind == v1.EventKind_SNAPSHOT_START {
		model.loading, model.continuous = true, false
		model.watchStatus = "Fresh snapshot in progress; previous forest remains stale"
		return
	}
	if kind == v1.EventKind_SNAPSHOT {
		return
	}
	if kind == v1.EventKind_SNAPSHOT_END || kind == v1.EventKind_CREATE ||
		kind == v1.EventKind_UPDATE || kind == v1.EventKind_DELETE {
		records, _, sequence, _ := model.sdkView.Snapshot()
		model.installForest(records)
		model.sequence = sequence
		model.committed, model.loading, model.continuous = true, false, true
		model.watchStatus = ""
	}
	model.metadata, model.syncState = batch.GetMetadata(), batch.GetSyncState()
	model.intervalMS = batch.GetIntervalMs()
	model.lastReceived = time.Now()
}

func (model *Model) requireResync(message *watchBatchMsg, reason string) tea.Cmd {
	model.loading, model.continuous = false, false
	model.syncState = v1.SyncState_SYNC_RESYNC_REQUIRED
	model.watchStatus = "GAP / resync required: " + reason + "; r gets a new baseline"
	model.notice = "Discontinuity observed; resync starts a new baseline, not continuous replay"
	model.subscription = nil
	model.clearDetail()
	model.clearConfirmation()
	return disposeSubscription(message.subscription, message.stamp)
}

func errorText(err error) string {
	if remote, ok := errors.AsType[*client.Error](err); ok {
		return remote.Code.String() + ": " + safeFact(remote.Message)
	}
	if errors.Is(err, io.EOF) {
		return "end of stream"
	}
	if err == nil {
		return "no error supplied"
	}
	return safeFact(err.Error())
}
