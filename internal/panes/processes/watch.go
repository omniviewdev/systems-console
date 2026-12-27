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
	subscription *client.Subscription
	err          error
	batches      []*v1.Batch
	stamp        messageStamp
}

type disposedMsg struct {
	err   error
	stamp messageStamp
}

type clockMsg struct{ stamp messageStamp }

func openWatchCommand(ctx context.Context, broker *client.Client, stamp messageStamp, subtree string) tea.Cmd {
	request := &v1.Request{
		Probe: processProbeID, Operation: v1.Operation_WATCH,
		IntervalMs: processIntervalMS, Fields: []string{"cpu_cores"},
	}
	if subtree != "" {
		request.Filter = &v1.Filter{CgroupSubtree: subtree}
	}
	return func() tea.Msg {
		subscription, err := broker.Watch(ctx, request)
		return watchOpenedMsg{stamp: stamp, subscription: subscription, err: err}
	}
}

func receiveCommand(ctx context.Context, subscription *client.Subscription, stamp messageStamp) tea.Cmd {
	return func() tea.Msg {
		batches, err := subscription.RecvBatch(ctx)
		return watchBatchMsg{stamp: stamp, subscription: subscription, batches: batches, err: err}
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
		model.watchStatus = "Watch unavailable: " + errorText(message.err)
		if remote, ok := errors.AsType[*client.Error](message.err); ok && model.cgroup.subtree != "" &&
			remote.Code == v1.Code_UNSUPPORTED {
			model.watchStatus = "Control group filter not supported here: " + safeFact(remote.Message) +
				" · o clears it"
		}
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
		model.watchStatus = "Watch stopped: " + errorText(message.err)
		model.subscription = nil
		model.clearConfirmation()
		model.clearDetail()
		return disposeSubscription(message.subscription, message.stamp)
	}
	changed := false
	defer func() {
		if changed {
			records, _, sequence, _ := model.sdkView.Snapshot()
			model.sequence = sequence
			model.installForest(records)
			model.observeSelectedResources()
		}
	}()
	for _, batch := range message.batches {
		if batch.GetLost() > 0 {
			model.lost += min(batch.GetLost(), math.MaxUint64-model.lost)
			return model.requireResync(message, "known loss="+strconv.FormatUint(batch.GetLost(), 10))
		}
		if model.cgroup.filterIgnoredBy(batch) {
			return model.rejectIgnoredFilter(message)
		}
		if err := model.sdkView.Apply(batch); err != nil {
			return model.requireResync(message, batch.GetKind().String()+": "+errorText(err))
		}
		changed = model.applyWatchBatch(batch) || changed
	}
	return receiveCommand(model.viewContext, message.subscription, message.stamp)
}

func (model *Model) applyWatchBatch(batch *v1.Batch) bool {
	kind := batch.GetKind()
	if kind == v1.EventKind_SNAPSHOT_START {
		model.loading, model.continuous = true, false
		model.watchStatus = "Snapshot in progress…"
		return false
	}
	if kind == v1.EventKind_SNAPSHOT {
		return false
	}
	changed := kind == v1.EventKind_SNAPSHOT_END || kind == v1.EventKind_CREATE ||
		kind == v1.EventKind_UPDATE || kind == v1.EventKind_DELETE
	if changed {
		model.committed, model.loading, model.continuous = true, false, true
		model.watchStatus = ""
	}
	model.metadata, model.syncState = batch.GetMetadata(), batch.GetSyncState()
	if generation := batch.GetSourceGeneration(); generation != "" {
		if model.sourceGeneration != "" && model.sourceGeneration != generation {
			model.history = resourceHistory{}
		}
		model.sourceGeneration = generation
	}
	model.intervalMS = batch.GetIntervalMs()
	model.lastReceived = time.Now()
	return changed
}

// rejectIgnoredFilter stops a watch whose broker returned a process outside the requested group: such a
// broker predates the selector, and none of its records is shown as a member.
func (model *Model) rejectIgnoredFilter(message *watchBatchMsg) tea.Cmd {
	model.loading, model.continuous = false, false
	model.cgroup.ignored = true
	model.watchStatus = filterIgnored
	model.subscription = nil
	model.resetData()
	model.clearDetail()
	model.clearConfirmation()
	return disposeSubscription(message.subscription, message.stamp)
}

func (model *Model) requireResync(message *watchBatchMsg, reason string) tea.Cmd {
	model.loading, model.continuous = false, false
	model.syncState = v1.SyncState_SYNC_RESYNC_REQUIRED
	model.watchStatus = "GAP: " + reason
	model.notice = "Resync required"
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
