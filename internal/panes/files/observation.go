package files

import (
	"context"
	"errors"
	"sync"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
)

const observationContractVersion = 1

// The SDK owns stream validation and checkpoints. This adapter only binds that
// lifetime to one pane target, independently of directory listing commands.
type observationSubscription interface {
	Recv(context.Context) (*v1.Batch, error)
	Close() error
	Checkpoint() (client.FilesystemObservationCheckpoint, bool)
	UnchangedSince(client.FilesystemObservationCheckpoint) bool
}

type observationSource interface {
	open(context.Context, *v1.FilesystemObserveRequest) (observationSubscription, error)
}

type sdkObservationSource struct {
	client *client.Client
}

func (source sdkObservationSource) open(
	ctx context.Context, request *v1.FilesystemObserveRequest,
) (observationSubscription, error) {
	subscription, err := source.client.FilesystemObserve(ctx, request)
	if err != nil {
		return nil, err
	}
	return subscription, nil
}

type observationOwner struct {
	ctx          context.Context
	cancel       context.CancelFunc
	source       observationSource
	request      *v1.FilesystemObserveRequest
	subscription observationSubscription
	target       location
	recvMu       sync.Mutex
	mu           sync.Mutex
	abandoned    bool
}

func newObservationOwner(ctx context.Context, source observationSource, target *location) *observationOwner {
	ctx, cancel := context.WithCancel(ctx)
	selection := target.clone()
	selection.root = &v1.FilesystemRoot{
		Reference: copyRoot(target.root.GetReference()), NameEncoding: target.root.GetNameEncoding(),
	}
	return &observationOwner{
		ctx: ctx, cancel: cancel, source: source, target: selection,
		request: &v1.FilesystemObserveRequest{
			Target: selection.wire(), ContractVersion: observationContractVersion,
		},
	}
}

func (owner *observationOwner) receive() (*v1.Batch, error) {
	owner.recvMu.Lock()
	defer owner.recvMu.Unlock()
	if err := owner.ctx.Err(); err != nil {
		return nil, err
	}
	owner.mu.Lock()
	subscription := owner.subscription
	owner.mu.Unlock()
	if subscription == nil {
		var err error
		subscription, err = owner.subscribe()
		if err != nil {
			return nil, err
		}
	}
	return subscription.Recv(owner.ctx)
}

func (owner *observationOwner) subscribe() (observationSubscription, error) {
	opened, err := owner.source.open(owner.ctx, owner.request)
	owner.mu.Lock()
	abandoned := owner.abandoned || owner.ctx.Err() != nil
	if err == nil && opened != nil && !abandoned {
		owner.subscription = opened
	}
	owner.mu.Unlock()
	if err != nil || abandoned {
		if opened != nil {
			err = errors.Join(err, opened.Close())
		}
		if abandoned {
			cause := owner.ctx.Err()
			if cause == nil {
				cause = context.Canceled
			}
			err = errors.Join(cause, err)
		}
		return nil, err
	}
	if opened == nil {
		return nil, errors.New("filesystem observation returned no subscription")
	}
	return opened, nil
}

// shutdown never waits for Recv or the unary gate. A late subscribe return owns
// closing its result when cancellation won the race before attachment.
func (owner *observationOwner) shutdown(session uint64) tea.Cmd {
	owner.mu.Lock()
	if owner.abandoned {
		owner.mu.Unlock()
		return nil
	}
	owner.abandoned = true
	subscription := owner.subscription
	owner.subscription = nil
	owner.mu.Unlock()
	owner.cancel()
	if subscription == nil {
		return nil
	}
	return func() tea.Msg {
		return cleanupMsg{session: session, err: subscription.Close()}
	}
}

func (owner *observationOwner) checkpoint() observationRefresh {
	owner.mu.Lock()
	defer owner.mu.Unlock()
	if owner.abandoned || owner.subscription == nil {
		return observationRefresh{}
	}
	checkpoint, valid := owner.subscription.Checkpoint()
	return observationRefresh{owner: owner, checkpoint: checkpoint, valid: valid}
}

func (owner *observationOwner) unchanged(checkpoint client.FilesystemObservationCheckpoint) bool {
	owner.mu.Lock()
	defer owner.mu.Unlock()
	return !owner.abandoned && owner.subscription != nil && owner.subscription.UnchangedSince(checkpoint)
}

func (model *Model) receiveObservation() tea.Cmd {
	owner, session, stamp := model.observation, model.sessionEpoch, model.observationEpoch
	return func() tea.Msg {
		batch, err := owner.receive()
		return observationMsg{owner: owner, session: session, epoch: stamp, batch: batch, err: err}
	}
}

func (model *Model) toggleObservation() tea.Cmd {
	if model.picker || model.target == nil {
		model.status = "Open a directory to observe"
		return nil
	}
	if model.observation != nil {
		model.observationStopped = false
		model.status = "Observation off"
		return model.stopObservation()
	}
	if model.live {
		cleanup := sequence(model.resetReconciliation(), model.invalidateDirectory())
		return sequence(cleanup, model.toggleObservation())
	}
	root := model.target.root
	if !root.GetObserveMetadataAllowed() {
		model.status = "Observation disabled for this root"
		return nil
	}
	if !root.GetObserveMetadataSupported() {
		model.status = "Observation unsupported"
		if reason := root.GetObserveMetadataReason(); reason != "" {
			model.status += " · " + reason
		}
		return nil
	}
	if model.observationSource == nil || model.observationLimit == 0 {
		model.status = "Observation unavailable"
		return nil
	}
	if uint64(len(model.target.components)) > uint64(model.observationPathLimit) {
		model.status = "Observation path bound exceeded"
		return nil
	}
	model.observationEpoch++
	model.observation = newObservationOwner(model.sessionCtx, model.observationSource, model.target)
	model.observationTarget = &model.observation.target
	model.observationReady, model.observationStopped = false, false
	model.status = "Starting observation…"
	return model.receiveObservation()
}

func (model *Model) stopObservation() tea.Cmd {
	model.observationEpoch++
	model.observationReady = false
	owner := model.observation
	model.observation = nil
	if owner == nil {
		return nil
	}
	return owner.shutdown(model.sessionEpoch)
}

func (model *Model) resetObservation() tea.Cmd {
	cleanup := model.stopObservation()
	model.observationTarget = nil
	model.observationStopped, model.knownChanged, model.selectionStale = false, false, false
	return cleanup
}

func (model *Model) acceptObservation(message *observationMsg) tea.Cmd {
	if !model.active || model.picker || message.session != model.sessionEpoch ||
		message.epoch != model.observationEpoch || message.owner != model.observation ||
		model.target == nil || !sameLocation(&message.owner.target, model.target) {
		return message.owner.shutdown(message.session)
	}
	if message.err != nil || message.batch == nil {
		cleanup := model.stopObservation()
		model.observationStopped = true
		model.status = "Observation stopped · w restart"
		if message.err != nil {
			model.status = "Observation stopped · " + describeError(message.err)
		}
		return sequence(cleanup, model.invalidateDirectory())
	}
	observation := message.batch.GetFilesystemObservation()
	switch {
	case observation.GetReady() != nil:
		model.observationReady = true
		model.status = ""
	case observation.GetDirectoryDirty() != nil:
		return tea.Batch(model.invalidateDirectory(), model.receiveObservation())
	default:
		cleanup := model.stopObservation()
		model.observationStopped = true
		model.status = "Observation stopped · invalid response"
		return sequence(cleanup, model.invalidateDirectory())
	}
	return model.receiveObservation()
}

func (model *Model) invalidateDirectory() tea.Cmd {
	model.knownChanged, model.selectionStale, model.restart = true, true, true
	model.loading = false
	model.listID = 0
	model.refresh = observationRefresh{}
	if model.viewCancel != nil {
		model.viewCancel()
		model.viewCancel = nil
	}
	model.invalidateSelection()
	owner := model.owner
	model.owner = nil
	if owner == nil {
		return nil
	}
	return owner.shutdown(model.sessionEpoch)
}

// invalidateSelection preserves displayed evidence but abandons pending SDK
// ownership. Cached metadata and preview bytes require explicit refresh or inspection.
func (model *Model) invalidateSelection() {
	if model.selectCancel != nil {
		model.selectCancel()
		model.selectCancel = nil
	}
	model.selectCtx = nil
	if model.readCancel != nil {
		model.readCancel()
		model.readCancel = nil
	}
	if model.readOwner != nil {
		model.readOwner.Abandon()
		model.readOwner = nil
	}
	model.metadataID, model.readID = 0, 0
	model.metadataBusy, model.previewBusy, model.openAfterStat = false, false, false
}

func (model *Model) observationStatus() string {
	switch {
	case model.observationStopped:
		return "STOPPED · STALE · w restart"
	case model.knownChanged:
		return "CHANGED · r refresh"
	case model.observationReady:
		return "OBSERVING"
	case model.observation != nil:
		return "STARTING"
	default:
		return ""
	}
}

func (model *Model) observationCoverage(coverage string) string {
	if state := model.observationStatus(); state != "" {
		return state + " · " + coverage
	}
	return coverage
}

func observationPolicy(root *v1.FilesystemRoot) string {
	if !root.GetObserveMetadataAllowed() {
		return "disabled"
	}
	if !root.GetObserveMetadataSupported() {
		return "unsupported"
	}
	if root.GetReconciliationSupported() {
		return "available · w hints / W Live"
	}
	return "available · w starts"
}
