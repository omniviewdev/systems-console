package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"google.golang.org/protobuf/proto"

	"github.com/omniviewdev/systems-console/internal/ui"
)

type observationSourceFunc func(context.Context, *v1.FilesystemObserveRequest) (observationSubscription, error)

func (open observationSourceFunc) open(
	ctx context.Context, request *v1.FilesystemObserveRequest,
) (observationSubscription, error) {
	return open(ctx, request)
}

type observationTestEvent struct {
	batch *v1.Batch
	err   error
}

// This local owner fake models checkpoint advancement before delivery to Update.
// Each test has one outstanding checkpoint; it never constructs SDK internals.
type observationTestSubscription struct {
	events             chan observationTestEvent
	started            chan struct{}
	mu                 sync.Mutex
	sequence           uint64
	checkpointSequence uint64
	receives           int
	closes             int
	ready              bool
	stopped            bool
}

func newObservationTestSubscription() *observationTestSubscription {
	return &observationTestSubscription{
		events: make(chan observationTestEvent, 8), started: make(chan struct{}, 8),
	}
}

func (subscription *observationTestSubscription) Recv(ctx context.Context) (*v1.Batch, error) {
	subscription.mu.Lock()
	subscription.receives++
	subscription.mu.Unlock()
	subscription.started <- struct{}{}
	var event observationTestEvent
	select {
	case event = <-subscription.events:
	case <-ctx.Done():
		event.err = ctx.Err()
	}
	subscription.mu.Lock()
	defer subscription.mu.Unlock()
	if event.err != nil {
		subscription.stopped = true
		return nil, event.err
	}
	if subscription.stopped {
		return nil, context.Canceled
	}
	subscription.sequence++
	if event.batch.GetFilesystemObservation().GetReady() != nil {
		subscription.ready = true
	}
	return event.batch, nil
}

func (subscription *observationTestSubscription) Close() error {
	subscription.mu.Lock()
	defer subscription.mu.Unlock()
	subscription.closes++
	subscription.stopped = true
	return nil
}

func (subscription *observationTestSubscription) Checkpoint() (client.FilesystemObservationCheckpoint, bool) {
	subscription.mu.Lock()
	defer subscription.mu.Unlock()
	subscription.checkpointSequence = subscription.sequence
	return client.FilesystemObservationCheckpoint{}, subscription.ready && !subscription.stopped
}

func (subscription *observationTestSubscription) UnchangedSince(client.FilesystemObservationCheckpoint) bool {
	subscription.mu.Lock()
	defer subscription.mu.Unlock()
	return subscription.ready && !subscription.stopped && subscription.sequence == subscription.checkpointSequence
}

type observationSubscriptionCounts struct {
	receives int
	closes   int
}

func (subscription *observationTestSubscription) counts() observationSubscriptionCounts {
	subscription.mu.Lock()
	defer subscription.mu.Unlock()
	return observationSubscriptionCounts{receives: subscription.receives, closes: subscription.closes}
}

func observationTestBatch(target *location, ready bool) *v1.Batch {
	observation := &v1.FilesystemObservation{ContractVersion: 1, Target: target.wire()}
	if ready {
		observation.Update = &v1.FilesystemObservation_Ready{Ready: &v1.FilesystemObservationReady{
			Backend: "test-owner", DirectoryIdentity: []byte("owned-directory"),
			MaxObservations: 2, MaxPathComponents: 32,
		}}
	} else {
		observation.Update = &v1.FilesystemObservation_DirectoryDirty{DirectoryDirty: &v1.FilesystemDirectoryDirty{}}
	}
	return &v1.Batch{FilesystemObservation: observation}
}

type observationFixture struct {
	api     *sortedViewAPI
	request *v1.FilesystemObserveRequest
	opens   int
	lists   int
}

func newObservationFixture(t *testing.T) (*Model, *observationTestSubscription, *observationFixture) {
	t.Helper()
	fixture := &observationFixture{}
	entries := []*v1.FilesystemEntry{
		{Name: []byte("z10"), DisplayName: "z10", AccessibleName: true},
		{Name: []byte("z2"), DisplayName: "z2", AccessibleName: true},
	}
	fixture.api = &sortedViewAPI{directoryScript: &directoryScript{
		list: func(context.Context, *v1.FilesystemListRequest) (*v1.FilesystemListResult, error) {
			fixture.lists++
			return &v1.FilesystemListResult{Entries: entries, EndOfDirectory: true}, nil
		},
		close: func(context.Context, *v1.FilesystemCloseRequest) error { return nil },
	}}
	model := newSortedViewModel(t, fixture.api)
	model.target.root.ObserveMetadataAllowed, model.target.root.ObserveMetadataSupported = true, true
	model.observationLimit, model.observationPathLimit = 2, 32
	model.table = fileTable()
	model.rows = directoryRows{encoding: model.target.root.GetNameEncoding()}
	if !model.rows.add(entries, 1, 0, "") {
		t.Fatal("observation fixture exceeded its row bound")
	}
	model.table.Sync(&model.rows)
	model.beginView()
	model.layout()
	subscription := newObservationTestSubscription()
	model.observationSource = observationSourceFunc(func(
		_ context.Context, request *v1.FilesystemObserveRequest,
	) (observationSubscription, error) {
		fixture.opens++
		fixture.request = request
		return subscription, nil
	})
	t.Cleanup(func() {
		if cleanup := model.stopObservation(); cleanup != nil {
			cleanup()
		}
		if cleanup := model.stopView(); cleanup != nil {
			cleanup()
		}
	})
	return model, subscription, fixture
}

func readyObservation(t *testing.T, model *Model, subscription *observationTestSubscription) tea.Cmd {
	t.Helper()
	subscription.events <- observationTestEvent{batch: observationTestBatch(model.target, true)}
	command := model.toggleObservation()
	if command == nil || model.observationReady {
		t.Fatal("explicit start did not await Ready")
	}
	message := command().(observationMsg)
	if model.observationReady {
		t.Fatal("background receive changed pane presentation")
	}
	next := model.acceptObservation(&message)
	if !model.observationReady || next == nil {
		t.Fatal("Ready did not establish the explicit observation")
	}
	return next
}

func acceptObservationPage(t *testing.T, model *Model) tea.Cmd {
	t.Helper()
	page, err := model.owner.fetch(model.viewCtx)
	return model.acceptPage(&pageMsg{
		owner: model.owner, page: page, err: err,
		epoch: epoch{session: model.sessionEpoch, view: model.viewEpoch, request: model.listID},
	})
}

func TestObservationStartAndDirtyNeverScanOrClearExistingEvidence(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newObservationFixture(t)
	model.knownChanged, model.selectionStale = true, true
	before := model.rows.at(0).native
	next := readyObservation(t, model, subscription)
	if !model.knownChanged || !model.selectionStale || model.nativeOrder || model.rows.at(0).native != before {
		t.Fatal("Ready claimed freshness, changed order, or rebuilt cached rows")
	}
	subscription.events <- observationTestEvent{batch: observationTestBatch(model.target, false)}
	dirty := next().(observationMsg)
	model.acceptObservation(&dirty)
	model.Resize(80, 24)
	model.Resize(120, 40)
	if fixture.opens != 1 || fixture.lists != 0 || fixture.api.stats != 0 || fixture.api.reads != 0 {
		t.Fatal("watch start, Dirty, or resize launched an implicit metadata/content scan")
	}
	if model.rows.Len() != 2 || !model.knownChanged || !model.observationReady || model.loadNext() != nil {
		t.Fatal("Dirty discarded rows, stopped a live source, or allowed paging")
	}
}

func TestObservationRequiresCurrentDirectoryGrantSupportAndBounds(t *testing.T) {
	t.Parallel()
	for _, denied := range []string{"roots", "grant", "support", "limit", "path"} {
		t.Run(denied, func(t *testing.T) {
			t.Parallel()
			model, _, fixture := newObservationFixture(t)
			switch denied {
			case "roots":
				model.picker = true
			case "grant":
				model.target.root.ObserveMetadataAllowed = false
			case "support":
				model.target.root.ObserveMetadataSupported = false
			case "limit":
				model.observationLimit = 0
			case "path":
				model.observationPathLimit = 0
			}
			if model.toggleObservation() != nil || model.observation != nil || fixture.opens != 0 ||
				fixture.lists != 0 {
				t.Fatal("observation escaped current-directory consent or negotiated bounds")
			}
		})
	}
}

func TestObservationOwnerSnapshotsExactNativeTarget(t *testing.T) {
	t.Parallel()
	target := location{root: testRoot(), components: []component{{native: string([]byte{255, 'd'}), display: "same"}}}
	expected := target.wire()
	subscription := newObservationTestSubscription()
	var request *v1.FilesystemObserveRequest
	owner := newObservationOwner(t.Context(), observationSourceFunc(func(
		_ context.Context, received *v1.FilesystemObserveRequest,
	) (observationSubscription, error) {
		request = received
		return subscription, nil
	}), &target)
	target.components[0] = component{native: "different", display: "same"}
	target.root.Reference.Generation = "different-root-generation"
	target.root.NameEncoding = v1.FilesystemNameEncoding_FILESYSTEM_NAME_ENCODING_WINDOWS_UTF16LE
	subscription.events <- observationTestEvent{batch: observationTestBatch(&owner.target, true)}
	if _, err := owner.receive(); err != nil {
		t.Fatal(err)
	}
	if request.GetContractVersion() != 1 || !proto.Equal(request.GetTarget(), expected) ||
		!proto.Equal(owner.target.wire(), expected) || sameLocation(&owner.target, &target) {
		t.Fatal("observation followed display text, mutable native selection, encoding, or root generation")
	}
	owner.shutdown(1)()
}

func TestLateObservationReadyAndDirtyCannotReattachAfterNavigation(t *testing.T) {
	t.Parallel()
	for _, ready := range []bool{true, false} {
		t.Run(fmt.Sprintf("ready=%t", ready), func(t *testing.T) {
			t.Parallel()
			model, subscription, fixture := newObservationFixture(t)
			var message observationMsg
			if ready {
				subscription.events <- observationTestEvent{batch: observationTestBatch(model.target, true)}
				message = model.toggleObservation()().(observationMsg)
			} else {
				next := readyObservation(t, model, subscription)
				subscription.events <- observationTestEvent{batch: observationTestBatch(model.target, false)}
				message = next().(observationMsg)
			}
			if cleanup := model.showRoots(false); cleanup != nil {
				cleanup()
			}
			model.startDirectory("Returning explicitly")
			model.acceptObservation(&message)
			closes := subscription.counts().closes
			if model.observation != nil || model.observationReady || model.knownChanged ||
				fixture.opens != 1 || fixture.lists != 0 || closes != 1 {
				t.Fatal("late source event attached to a later visit of the same native target")
			}
		})
	}
}

func TestLateObservationAfterSessionCloseCannotChangePane(t *testing.T) {
	t.Parallel()
	model, subscription, _ := newObservationFixture(t)
	next := readyObservation(t, model, subscription)
	subscription.events <- observationTestEvent{batch: observationTestBatch(model.target, false)}
	late := next().(observationMsg)
	if cleanup := model.Bind(nil); cleanup != nil {
		cleanup()
	}
	model.acceptObservation(&late)
	closes := subscription.counts().closes
	if model.active || model.observation != nil || model.observationReady || model.knownChanged || closes != 1 {
		t.Fatal("late event survived session shutdown")
	}
}

type observationDirectoryLifetime struct {
	abandoned bool
	closed    bool
}

func (directory *observationDirectoryLifetime) Abandon() { directory.abandoned = true }

func (directory *observationDirectoryLifetime) Close(context.Context) error {
	directory.closed = true
	return nil
}

func TestObservationDirtyAbandonsPagingAndPreviewButKeepsStaleRows(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newObservationFixture(t)
	next := readyObservation(t, model, subscription)
	directory := &observationDirectoryLifetime{}
	cursor := &cursorOwner{sessionCtx: t.Context(), directory: directory, work: model.work}
	model.owner, model.loading, model.listID = cursor, true, 91
	stamp := epoch{session: model.sessionEpoch, view: model.viewEpoch, request: model.listID}
	model.metadataKey, model.metadata = model.rows.at(0).key, &v1.FilesystemEntry{Metadata: testPreviewMetadata()}
	model.selectCtx, model.selectCancel = context.WithCancel(model.viewCtx)
	selectionContext := model.selectCtx
	model.preview = testPreviewContent(t, &v1.FilesystemReadResult{Data: []byte("cached range"), RequestedLength: 12})
	cachedPreview, cachedMetadata := model.preview, model.metadata
	payload := []byte("pending range")
	pending := testPendingPreview(t, &v1.FilesystemReadResult{Data: payload, RequestedLength: uint32(len(payload))})
	model.readOwner, model.metadataBusy, model.previewBusy = pending, true, true
	model.readID, model.metadataID = 92, 93
	subscription.events <- observationTestEvent{batch: observationTestBatch(model.target, false)}
	message := next().(observationMsg)
	commands := model.acceptObservation(&message)().(tea.BatchMsg)
	commands[0]()
	if !directory.abandoned || !directory.closed || selectionContext.Err() == nil || model.owner != nil ||
		model.readOwner != nil || model.previewBusy || model.metadataBusy || model.loading || !model.selectionStale {
		t.Fatal("Dirty left continuation or selected work admitted")
	}
	if model.rows.Len() != 2 || model.metadata != cachedMetadata || model.preview != cachedPreview ||
		pending.Take() != nil || !bytes.Equal(payload, make([]byte, len(payload))) || model.loadNext() != nil {
		t.Fatal("Dirty deleted displayed evidence, retained pending bytes, or allowed paging")
	}
	if !strings.Contains(strings.Join(model.metadataLines(), "\n"), "STALE") ||
		!strings.Contains(strings.Join(model.previewLines(60, 8), "\n"), "STALE") {
		t.Fatal("selected cached evidence did not become visibly stale")
	}
	lateMetadata := stamp
	lateMetadata.request = 93
	model.acceptMetadata(&metadataMsg{epoch: lateMetadata, key: model.metadataKey, entry: &v1.FilesystemEntry{}})
	latePreview := stamp
	latePreview.request = 92
	model.acceptPreview(&previewMsg{epoch: latePreview, key: model.metadataKey, owner: pending})
	if model.metadata != cachedMetadata || model.preview != cachedPreview {
		t.Fatal("late selected work replaced stale cached evidence")
	}
	if cleanup := model.acceptPage(&pageMsg{owner: cursor, epoch: stamp}); cleanup != nil {
		cleanup()
	}
	if model.rows.Len() != 2 || fixture.lists != 0 || fixture.api.stats != 0 || fixture.api.reads != 0 {
		t.Fatal("late paging mutated stale rows or Dirty launched replacement work")
	}
}

func TestObservationRefreshCannotClearSDKHintAheadOfUIMessage(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newObservationFixture(t)
	next := readyObservation(t, model, subscription)
	model.restartBrowsing()
	if !model.refresh.valid {
		t.Fatal("explicit refresh did not capture SDK evidence")
	}
	subscription.events <- observationTestEvent{batch: observationTestBatch(model.target, false)}
	delayed := next().(observationMsg)
	if model.knownChanged {
		t.Fatal("receive changed UI state before Update")
	}
	if cleanup := acceptObservationPage(t, model); cleanup != nil {
		cleanup()
	}
	if !model.knownChanged || !model.selectionStale || model.owner != nil || model.rows.Len() != 2 ||
		model.loadNext() != nil || fixture.lists != 1 || fixture.opens != 1 {
		t.Fatal("listing completion cleared a hint accepted by SDK ahead of its UI message")
	}
	model.acceptObservation(&delayed)
	if !model.knownChanged || !model.observationReady || fixture.lists != 1 {
		t.Fatal("delayed Dirty restarted listing or lost invalidation")
	}
}

func TestObservationRefreshAndOrderToggleKeepSourceAndRebuildSelectedNameIndex(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newObservationFixture(t)
	readyObservation(t, model, subscription)
	observation, observationEpoch := model.observation, model.observationEpoch
	model.knownChanged = true
	model.restartBrowsing()
	acceptObservationPage(t, model)
	if model.knownChanged || model.nativeOrder || model.rows.at(0).native != "z2" || fixture.lists != 1 {
		t.Fatal("matching refresh failed to clear changed evidence or preserve natural Name order")
	}
	previous := model.owner
	model.restartBrowsing()
	previous.shutdown(model.sessionEpoch)()
	acceptObservationPage(t, model)
	if fixture.lists != 2 || model.owner.sorted == nil {
		t.Fatal("explicit Name refresh reused the old SDK index")
	}
	previous = model.owner
	model.toggleOrder()
	previous.shutdown(model.sessionEpoch)()
	if model.owner.native == nil || !model.nativeOrder || model.observation != observation ||
		model.observationEpoch != observationEpoch || observation.ctx.Err() != nil || fixture.opens != 1 {
		t.Fatal("refresh or sort toggle replaced the established observation")
	}
}

func TestObservationTerminalGapStopsUntilExplicitWatchRestart(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newObservationFixture(t)
	next := readyObservation(t, model, subscription)
	subscription.events <- observationTestEvent{err: errors.New("attachment lost")}
	message := next().(observationMsg)
	if cleanup := model.acceptObservation(&message); cleanup != nil {
		cleanup()
	}
	if model.observation != nil || model.observationReady || !model.observationStopped || !model.knownChanged {
		t.Fatal("terminal gap left observation active or rows trusted")
	}
	model.restartBrowsing()
	acceptObservationPage(t, model)
	if fixture.opens != 1 || model.observation != nil || !model.observationStopped || !model.knownChanged {
		t.Fatal("r implicitly restarted a lost source or cleared evidence without a checkpoint")
	}
	restarted := newObservationTestSubscription()
	model.observationSource = observationSourceFunc(func(
		context.Context, *v1.FilesystemObserveRequest,
	) (observationSubscription, error) {
		fixture.opens++
		return restarted, nil
	})
	readyObservation(t, model, restarted)
	if fixture.opens != 2 || model.observationStopped || !model.knownChanged {
		t.Fatal("explicit w restart failed or Ready claimed stale rows were fresh")
	}
}

func TestObservationCanceledSubscribeClosesLateOwnerWithoutReceiving(t *testing.T) {
	t.Parallel()
	for _, closeOwner := range []bool{true, false} {
		t.Run(fmt.Sprintf("close-owner=%t", closeOwner), func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			started, release := make(chan struct{}), make(chan struct{})
			subscription := newObservationTestSubscription()
			owner := newObservationOwner(ctx, observationSourceFunc(func(
				context.Context, *v1.FilesystemObserveRequest,
			) (observationSubscription, error) {
				close(started)
				<-release
				return subscription, nil
			}), &location{root: testRoot()})
			finished := make(chan error, 1)
			go func() { _, err := owner.receive(); finished <- err }()
			receive(t, started)
			if closeOwner {
				if command := owner.shutdown(1); command != nil {
					t.Fatal("pending subscribe exposed an unowned subscription")
				}
			} else {
				cancel()
			}
			close(release)
			if err := receive(t, finished); !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled subscribe returned %v", err)
			}
			owner.shutdown(1)
			counts := subscription.counts()
			if counts.receives != 0 || counts.closes != 1 || owner.checkpoint().valid {
				t.Fatal("late subscribe leaked ownership, received after close, or retained a checkpoint")
			}
		})
	}
}

func TestObservationStoppedBeforeSubscribeNeverOpensStream(t *testing.T) {
	t.Parallel()
	calls := 0
	owner := newObservationOwner(t.Context(), observationSourceFunc(func(
		context.Context, *v1.FilesystemObserveRequest,
	) (observationSubscription, error) {
		calls++
		return nil, errors.New("unexpected subscribe")
	}), &location{root: testRoot()})
	owner.shutdown(1)
	if _, err := owner.receive(); !errors.Is(err, context.Canceled) || calls != 0 {
		t.Fatal("closed owner admitted a subscribe")
	}
}

func TestObservationRecvAndCloseDoNotWaitForUnaryGate(t *testing.T) {
	t.Parallel()
	model, subscription, _ := newObservationFixture(t)
	if err := model.work.acquire(t.Context(), t.Context()); err != nil {
		t.Fatal(err)
	}
	defer model.work.release()
	subscription.events <- observationTestEvent{batch: observationTestBatch(model.target, true)}
	command := model.toggleObservation()
	messages := make(chan observationMsg, 1)
	go func() { messages <- command().(observationMsg) }()
	ready := receive(t, messages)
	receive(t, subscription.started)
	next := model.acceptObservation(&ready)
	go func() { messages <- next().(observationMsg) }()
	receive(t, subscription.started)
	if cleanup := model.toggleObservation(); cleanup != nil {
		cleanup()
	}
	stopped := receive(t, messages)
	if !errors.Is(stopped.err, context.Canceled) || model.observation != nil || model.observationReady {
		t.Fatal("blocked receiver or close waited for unary admission")
	}
	closes := subscription.counts().closes
	if closes != 1 {
		t.Fatal("stream did not close exactly once")
	}
}

func TestObservationStatusFitsOwnedViewportBounds(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"OBSERVING", "STARTING", "CHANGED", "STOPPED"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			model := fileViewModel(t, ui.NewTheme(true, true))
			switch state {
			case "OBSERVING":
				model.observationReady = true
			case "STARTING":
				model.observation = &observationOwner{}
			case "CHANGED":
				model.observationReady, model.knownChanged, model.selectionStale = true, true, true
			case "STOPPED":
				model.observationStopped, model.knownChanged, model.selectionStale = true, true, true
			}
			model.preview = testPreviewContent(t, &v1.FilesystemReadResult{
				Data: []byte("owned fixture preview\n"), RequestedLength: previewBytes, Eof: true,
			})
			for _, size := range [][2]int{{80, 24}, {120, 40}} {
				assertFileViewBounds(t, model, size)
				if !strings.Contains(model.View().Content, state) {
					t.Fatalf("%dx%d hid observation status %s", size[0], size[1], state)
				}
			}
		})
	}
}

func TestObservationHelpAndRootDetailsKeysStayAvailable(t *testing.T) {
	t.Parallel()
	model, _, fixture := newObservationFixture(t)
	model.picker = true
	model.key(tea.KeyPressMsg{Code: 'd', Text: "d"})
	if !model.showDetails || model.CapturesInput() {
		t.Fatal("root detail key was captured or lost")
	}
	model.key(tea.KeyPressMsg{Code: 'i', Text: "i"})
	if model.showDetails {
		t.Fatal("existing root detail key stopped working")
	}
	model.key(tea.KeyPressMsg{Code: 'w', Text: "w"})
	if model.observation != nil || fixture.opens != 0 || fixture.lists != 0 {
		t.Fatal("root picker started an observation or listing")
	}
	watch, refresh, details := false, false, false
	for _, binding := range model.Help() {
		watch = watch || binding.Keys == "w"
		refresh = refresh || binding.Keys == "r" && strings.Contains(binding.Action, "observation")
		details = details || strings.Contains(binding.Keys, "d") && strings.Contains(binding.Action, "details")
	}
	if !watch || !refresh || !details {
		t.Fatal("help omitted observation, refresh lifetime, or detail keys")
	}
}

func TestObservationStopPreservesPendingRefreshCheckpointFailure(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newObservationFixture(t)
	next := readyObservation(t, model, subscription)
	model.restartBrowsing()
	subscription.events <- observationTestEvent{batch: observationTestBatch(model.target, false)}
	delayed := next().(observationMsg)
	if cleanup := model.toggleObservation(); cleanup != nil {
		cleanup()
	}
	if cleanup := acceptObservationPage(t, model); cleanup != nil {
		cleanup()
	}
	model.acceptObservation(&delayed)
	if !model.knownChanged || model.observation != nil || model.owner != nil || fixture.opens != 1 {
		t.Fatal("stopping observation erased invalidated refresh evidence ahead of a delayed hint")
	}
}
