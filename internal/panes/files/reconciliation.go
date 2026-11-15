package files

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
)

const (
	reconciliationStateBytes      = 512 << 10
	reconciliationContractVersion = 2
	reconciliationStoppedStatus   = "STOPPED · W starts Live · S Native"
)

var errReconciliationDisplayBound = errors.New("live display bound exceeded")

// The SDK owns transaction validation, membership, order, and stale state. This
// owner binds its semantic updates and bounded pages to one explicit pane visit.
type reconciliationSubscription interface {
	Recv(context.Context) (*client.FilesystemDirectoryUpdate, error)
	Page(uint64, int, int) (*client.FilesystemDirectoryPage, error)
	Close() error
}

type reconciliationSource interface {
	open(context.Context, *v1.FilesystemObserveRequest) (reconciliationSubscription, error)
}

type sdkReconciliationSource struct {
	client *client.Client
}

func (source sdkReconciliationSource) open(
	ctx context.Context, request *v1.FilesystemObserveRequest,
) (reconciliationSubscription, error) {
	subscription, err := source.client.FilesystemReconcile(ctx, request)
	if err != nil {
		return nil, err
	}
	return subscription, nil
}

type reconciliationOwner struct {
	ctx          context.Context
	cancel       context.CancelFunc
	source       reconciliationSource
	request      *v1.FilesystemObserveRequest
	subscription reconciliationSubscription
	target       location
	recvMu       sync.Mutex
	mu           sync.Mutex
	abandoned    bool
}

func newReconciliationOwner(
	ctx context.Context, source reconciliationSource, target *location, entries, stateBytes uint32,
) *reconciliationOwner {
	ctx, cancel := context.WithCancel(ctx)
	selection := target.clone()
	selection.root = &v1.FilesystemRoot{
		Reference: copyRoot(target.root.GetReference()), NameEncoding: target.root.GetNameEncoding(),
	}
	return &reconciliationOwner{
		ctx: ctx, cancel: cancel, source: source, target: selection,
		request: &v1.FilesystemObserveRequest{
			Target: selection.wire(), ContractVersion: reconciliationContractVersion,
			Reconciliation: &v1.FilesystemReconciliationOptions{
				Projection:    v1.FilesystemReconciliationProjection_FILESYSTEM_RECONCILIATION_PROJECTION_NAMES_AND_TYPES,
				MaxEntries:    min(entries, uint32(retainedRows)),
				MaxStateBytes: min(stateBytes, uint32(reconciliationStateBytes)),
			},
		},
	}
}

func (owner *reconciliationOwner) receive() (*client.FilesystemDirectoryUpdate, error) {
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

func (owner *reconciliationOwner) subscribe() (reconciliationSubscription, error) {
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
		return nil, errors.New("filesystem reconciliation returned no subscription")
	}
	return opened, nil
}

func (owner *reconciliationOwner) page(epoch uint64, offset, limit int) (*client.FilesystemDirectoryPage, error) {
	owner.mu.Lock()
	subscription, abandoned := owner.subscription, owner.abandoned
	owner.mu.Unlock()
	if abandoned || owner.ctx.Err() != nil || subscription == nil {
		return nil, context.Canceled
	}
	return subscription.Page(epoch, offset, limit)
}

func (owner *reconciliationOwner) current(epoch uint64) bool {
	page, err := owner.page(epoch, 0, 0)
	return err == nil && page != nil && page.Epoch == epoch && !page.Stale
}

func (owner *reconciliationOwner) materialize(epoch, source uint64) (directoryRows, bool, error) {
	rows := directoryRows{
		encoding: owner.target.root.GetNameEncoding(), source: strconv.FormatUint(source, 10),
	}
	total, stale := -1, false
	for offset := 0; ; {
		page, err := owner.page(epoch, offset, pageEntries)
		if err != nil {
			return directoryRows{}, true, err
		}
		if page == nil || page.Epoch != epoch || page.Total < 0 || page.Total > retainedRows ||
			page.Total > int(owner.request.GetReconciliation().GetMaxEntries()) ||
			total >= 0 && total != page.Total || offset+len(page.Entries) > page.Total ||
			len(page.Entries) != len(page.Changes) || len(page.Entries) > pageEntries {
			return directoryRows{}, true, errReconciliationDisplayBound
		}
		total, stale = page.Total, stale || page.Stale
		if !rows.appendReconciled(page.Entries, page.Changes, total) {
			return directoryRows{}, true, errReconciliationDisplayBound
		}
		offset += len(page.Entries)
		if offset == total {
			rows.filter("")
			return rows, stale, nil
		}
		if len(page.Entries) == 0 {
			return directoryRows{}, true, errReconciliationDisplayBound
		}
	}
}

// Like the cheap observer, reconciliation never holds the unary admission gate.
// Cancellation owns a late subscription even when the pane has already moved on.
func (owner *reconciliationOwner) shutdown(session uint64) tea.Cmd {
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

type reconciliationMsg struct {
	err     error
	update  *client.FilesystemDirectoryUpdate
	owner   *reconciliationOwner
	rows    directoryRows
	session uint64
	epoch   uint64
	stale   bool
}

func (model *Model) receiveReconciliation() tea.Cmd {
	owner, session, stamp := model.reconciliation, model.sessionEpoch, model.reconciliationEpoch
	return func() tea.Msg {
		update, err := owner.receive()
		message := reconciliationMsg{owner: owner, session: session, epoch: stamp, update: update, err: err}
		if err == nil && update != nil && update.Kind == client.FilesystemDirectoryUpdateCommitted {
			message.rows, message.stale, message.err = owner.materialize(update.Epoch, stamp)
		}
		return message
	}
}

func (model *Model) toggleReconciliation() tea.Cmd {
	if model.picker || model.target == nil {
		model.status = "Open a directory for Live names"
		return nil
	}
	if model.reconciliation != nil {
		cleanup := model.stopReconciliation()
		model.liveStopped = true
		model.status = reconciliationStoppedStatus
		return sequence(cleanup, model.invalidateDirectory())
	}
	root := model.target.root
	switch {
	case !root.GetObserveMetadataAllowed():
		model.status = "Live disabled · observation grant required"
	case !root.GetObserveMetadataSupported() || !root.GetReconciliationSupported():
		model.status = "Live unsupported · S Native"
	case model.reconciliationSource == nil || model.observationLimit == 0 ||
		model.liveEntryLimit == 0 || model.liveStateLimit == 0:
		model.status = "Live unavailable · S Native"
	case uint64(len(model.target.components)) > uint64(model.observationPathLimit):
		model.status = "Live path bound exceeded · S Native"
	default:
		cleanup := model.resetObservation()
		return sequence(cleanup, model.restartReconciliation())
	}
	return nil
}

func (model *Model) restartReconciliation() tea.Cmd {
	cleanup := sequence(model.stopReconciliation(), model.invalidateDirectory())
	model.beginView()
	model.live, model.cachedDirectory = true, true
	model.liveReady, model.liveStopped, model.liveLimited = false, false, false
	model.liveEpoch, model.liveAdded, model.liveUpdated, model.liveRemoved = 0, 0, 0, 0
	model.reconciliationEpoch++
	model.reconciliation = newReconciliationOwner(
		model.sessionCtx, model.reconciliationSource, model.target, model.liveEntryLimit, model.liveStateLimit,
	)
	model.status = "SYNCING · bounded names"
	return sequence(cleanup, model.receiveReconciliation())
}

func (model *Model) stopReconciliation() tea.Cmd {
	model.reconciliationEpoch++
	model.liveReady = false
	owner := model.reconciliation
	model.reconciliation = nil
	if owner == nil {
		return nil
	}
	return owner.shutdown(model.sessionEpoch)
}

func (model *Model) resetReconciliation() tea.Cmd {
	cleanup := model.stopReconciliation()
	model.live, model.liveStopped, model.liveLimited = false, false, false
	model.liveEpoch, model.liveAdded, model.liveUpdated, model.liveRemoved = 0, 0, 0, 0
	return cleanup
}

func (model *Model) acceptReconciliation(message *reconciliationMsg) tea.Cmd {
	if !model.active || model.picker || !model.live || message.session != model.sessionEpoch ||
		message.epoch != model.reconciliationEpoch || message.owner != model.reconciliation ||
		model.target == nil || !sameLocation(&message.owner.target, model.target) {
		return message.owner.shutdown(message.session)
	}
	if message.err != nil || message.update == nil {
		return model.failReconciliation(message.err)
	}
	switch message.update.Kind {
	case client.FilesystemDirectoryUpdateReady:
		model.liveReady = true
		model.status = "SYNCING · bounded names"
	case client.FilesystemDirectoryUpdateDirty:
		model.status = "STALE · reconciling names"
		return tea.Batch(model.invalidateDirectory(), model.receiveReconciliation())
	case client.FilesystemDirectoryUpdateCommitted:
		model.commitReconciliation(message)
	default:
		return model.failReconciliation(errors.New("invalid reconciliation update"))
	}
	return model.receiveReconciliation()
}

func (model *Model) failReconciliation(err error) tea.Cmd {
	cleanup := model.stopReconciliation()
	model.liveStopped = true
	status, typed := errors.AsType[*client.Error](err)
	model.liveLimited = errors.Is(err, errReconciliationDisplayBound) ||
		typed && status.Code == v1.Code_RESOURCE_EXHAUSTED
	model.status = reconciliationStoppedStatus
	if err != nil {
		model.status = describeError(err) + " · W retry · S Native"
	}
	return sequence(cleanup, model.invalidateDirectory())
}

func (model *Model) commitReconciliation(message *reconciliationMsg) {
	selected := ""
	if row := model.selectedRow(); row != nil {
		selected = row.native
	}
	model.invalidateSelection()
	model.selectionStale = true
	model.nativeOrder = false
	model.rows = message.rows
	model.rows.filter(model.filter)
	model.table.Sync(&model.rows)
	found := false
	for index := range model.rows.visible {
		if row := model.rows.at(index); row.native == selected {
			model.table.SetIndex(index, &model.rows)
			model.metadataKey = row.key
			found = true
			break
		}
	}
	if !found {
		model.clearSelection()
	}
	model.liveEpoch = message.update.Epoch
	model.liveAdded, model.liveUpdated, model.liveRemoved = message.update.Added, message.update.Updated, message.update.Removed
	model.indexTotal, model.indexBytes = 0, 0
	model.pageNumber, model.observed = 0, 0
	model.loading, model.eof = false, true
	model.knownChanged, model.restart = message.stale, message.stale
	if model.viewCtx == nil || model.viewCtx.Err() != nil {
		model.beginView()
	}
	model.status = ""
	model.layout()
}

func (model *Model) reconciliationStatus() string {
	if !model.live {
		return ""
	}
	switch {
	case model.liveLimited:
		return "LIMIT · STALE"
	case model.liveStopped:
		return "STOPPED · STALE"
	case !model.liveReady || model.liveEpoch == 0:
		return "LIVE · SYNCING · STALE"
	case model.knownChanged:
		return "LIVE · STALE"
	default:
		return "LIVE · RECONCILED"
	}
}

func (model *Model) reconciliationCounts() string {
	return fmt.Sprintf(
		"%d names · +%d ~%d −%d",
		model.rows.loaded,
		model.liveAdded,
		model.liveUpdated,
		model.liveRemoved,
	)
}
