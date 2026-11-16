package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
	"google.golang.org/protobuf/proto"

	"github.com/omniviewdev/systems-console/internal/ui"
)

type reconciliationSourceFunc func(context.Context, *v1.FilesystemObserveRequest) (reconciliationSubscription, error)

func (open reconciliationSourceFunc) open(
	ctx context.Context, request *v1.FilesystemObserveRequest,
) (reconciliationSubscription, error) {
	return open(ctx, request)
}

type reconciliationTestEvent struct {
	err     error
	update  *client.FilesystemDirectoryUpdate
	entries []*v1.FilesystemEntry
	changes []client.FilesystemDirectoryChangeKind
}

// This fake delivers complete SDK semantic updates, not wire transactions. Each
// commit supplies the SDK-ordered viewport directly; the pane must not sort it.
type reconciliationTestSubscription struct {
	events   chan reconciliationTestEvent
	started  chan struct{}
	entries  []*v1.FilesystemEntry
	changes  []client.FilesystemDirectoryChangeKind
	offsets  []int
	mu       sync.Mutex
	epoch    uint64
	fragment int
	total    int
	closes   int
	receives int
	stale    bool
}

func newReconciliationTestSubscription() *reconciliationTestSubscription {
	return &reconciliationTestSubscription{
		events: make(chan reconciliationTestEvent, 16), started: make(chan struct{}, 16), stale: true,
	}
}

func (subscription *reconciliationTestSubscription) Recv(
	ctx context.Context,
) (*client.FilesystemDirectoryUpdate, error) {
	subscription.mu.Lock()
	subscription.receives++
	subscription.mu.Unlock()
	subscription.started <- struct{}{}
	var event reconciliationTestEvent
	select {
	case event = <-subscription.events:
	case <-ctx.Done():
		event.err = ctx.Err()
	}
	subscription.mu.Lock()
	defer subscription.mu.Unlock()
	if event.err != nil {
		subscription.stale = true
		return nil, event.err
	}
	if event.update.Kind == client.FilesystemDirectoryUpdateDirty {
		subscription.stale = true
	}
	if event.update.Kind == client.FilesystemDirectoryUpdateCommitted {
		subscription.entries, subscription.changes = event.entries, event.changes
		subscription.epoch, subscription.stale = event.update.Epoch, false
	}
	return event.update, nil
}

func (subscription *reconciliationTestSubscription) Page(
	epoch uint64, offset, limit int,
) (*client.FilesystemDirectoryPage, error) {
	subscription.mu.Lock()
	defer subscription.mu.Unlock()
	if epoch != subscription.epoch || offset < 0 || limit < 0 || offset > len(subscription.entries) {
		return nil, errors.New("page epoch or offset changed")
	}
	total := len(subscription.entries)
	if subscription.total != 0 {
		total = subscription.total
	}
	page := &client.FilesystemDirectoryPage{Epoch: epoch, Total: total, Stale: subscription.stale}
	if limit == 0 {
		return page, nil
	}
	subscription.offsets = append(subscription.offsets, offset)
	if subscription.fragment > 0 {
		limit = min(limit, subscription.fragment)
	}
	end := min(len(subscription.entries), offset+limit)
	for _, entry := range subscription.entries[offset:end] {
		page.Entries = append(page.Entries, proto.Clone(entry).(*v1.FilesystemEntry))
	}
	page.Changes = slices.Clone(subscription.changes[offset:end])
	return page, nil
}

func (subscription *reconciliationTestSubscription) Close() error {
	subscription.mu.Lock()
	defer subscription.mu.Unlock()
	subscription.closes++
	subscription.stale = true
	return nil
}

type reconciliationTestCounts struct {
	receives int
	closes   int
}

func (subscription *reconciliationTestSubscription) counts() reconciliationTestCounts {
	subscription.mu.Lock()
	defer subscription.mu.Unlock()
	return reconciliationTestCounts{receives: subscription.receives, closes: subscription.closes}
}

func newReconciliationFixture(t *testing.T) (*Model, *reconciliationTestSubscription, *observationFixture) {
	t.Helper()
	model, _, fixture := newObservationFixture(t)
	subscription := newReconciliationTestSubscription()
	model.target.root.ReconciliationSupported = true
	model.liveEntryLimit, model.liveStateLimit = retainedRows, reconciliationStateBytes
	model.reconciliationSource = reconciliationSourceFunc(func(
		_ context.Context, request *v1.FilesystemObserveRequest,
	) (reconciliationSubscription, error) {
		fixture.opens++
		fixture.request = proto.Clone(request).(*v1.FilesystemObserveRequest)
		return subscription, nil
	})
	return model, subscription, fixture
}

// Bubble Tea's sequence message is private. Resolve only the returned command
// group, without executing the next Recv command produced by pane Update.
func fileCommandMessages(t *testing.T, command tea.Cmd) []tea.Msg {
	t.Helper()
	if command == nil {
		return nil
	}
	message := command()
	value := reflect.ValueOf(message)
	if !value.IsValid() || value.Kind() != reflect.Slice {
		return []tea.Msg{message}
	}
	var messages []tea.Msg
	for index := range value.Len() {
		child, ok := reflect.TypeAssert[tea.Cmd](value.Index(index))
		if !ok {
			t.Fatalf("unexpected command group %T", message)
		}
		messages = append(messages, fileCommandMessages(t, child)...)
	}
	return messages
}

func reconciliationCommandMessage(t *testing.T, command tea.Cmd) reconciliationMsg {
	t.Helper()
	for _, message := range fileCommandMessages(t, command) {
		if update, ok := message.(reconciliationMsg); ok {
			return update
		}
	}
	t.Fatal("command did not deliver a reconciliation update")
	return reconciliationMsg{}
}

func readyReconciliation(t *testing.T, model *Model, subscription *reconciliationTestSubscription) tea.Cmd {
	t.Helper()
	subscription.events <- reconciliationTestEvent{update: &client.FilesystemDirectoryUpdate{
		Kind: client.FilesystemDirectoryUpdateReady, Ready: &v1.FilesystemObservationReady{},
	}}
	message := reconciliationCommandMessage(t, model.toggleReconciliation())
	return model.acceptReconciliation(&message)
}

func reconciliationEntries(names ...string) []*v1.FilesystemEntry {
	entries := make([]*v1.FilesystemEntry, 0, len(names))
	for _, name := range names {
		entries = append(entries, &v1.FilesystemEntry{
			Name: []byte(name), DisplayName: name, AccessibleName: true,
			Type: v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE,
		})
	}
	return entries
}

func commitReconciliationFixture(
	t *testing.T, model *Model, subscription *reconciliationTestSubscription, command tea.Cmd,
	epoch uint64, entries []*v1.FilesystemEntry,
) tea.Cmd {
	t.Helper()
	changes := make([]client.FilesystemDirectoryChangeKind, len(entries))
	subscription.events <- reconciliationTestEvent{
		update:  &client.FilesystemDirectoryUpdate{Kind: client.FilesystemDirectoryUpdateCommitted, Epoch: epoch},
		entries: entries, changes: changes,
	}
	message := reconciliationCommandMessage(t, command)
	return model.acceptReconciliation(&message)
}

func TestLiveRequiresExplicitDirectoryConsentCapabilityAndBounds(t *testing.T) {
	t.Parallel()
	for _, denied := range []string{"picker", "grant", "native", "reconciliation", "source", "sources", "entries", "bytes", "path"} {
		t.Run(denied, func(t *testing.T) {
			t.Parallel()
			model, _, fixture := newReconciliationFixture(t)
			switch denied {
			case "picker":
				model.picker = true
			case "grant":
				model.target.root.ObserveMetadataAllowed = false
			case "native":
				model.target.root.ObserveMetadataSupported = false
			case "reconciliation":
				model.target.root.ReconciliationSupported = false
			case "source":
				model.reconciliationSource = nil
			case "sources":
				model.observationLimit = 0
			case "entries":
				model.liveEntryLimit = 0
			case "bytes":
				model.liveStateLimit = 0
			case "path":
				model.observationPathLimit = 0
			}
			if model.toggleReconciliation() != nil || model.live || fixture.opens != 0 ||
				fixture.lists != 0 || fixture.api.stats != 0 || fixture.api.reads != 0 {
				t.Fatal("Live escaped explicit directory consent, capability, or negotiated bounds")
			}
		})
	}
}

func TestLiveReadyRetainsStaleRowsAndRequestsNamesOnlyWithinBounds(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newReconciliationFixture(t)
	model.liveEntryLimit, model.liveStateLimit = 128, 64<<10
	model.metadata = &v1.FilesystemEntry{Metadata: testPreviewMetadata()}
	model.metadataKey = model.selectedRow().key
	cached := model.metadata
	readyReconciliation(t, model, subscription)
	options := fixture.request.GetReconciliation()
	if fixture.request.GetContractVersion() != 2 || options.GetMaxEntries() != 128 ||
		options.GetMaxStateBytes() != 64<<10 ||
		options.GetProjection() != v1.FilesystemReconciliationProjection_FILESYSTEM_RECONCILIATION_PROJECTION_NAMES_AND_TYPES ||
		!proto.Equal(fixture.request.GetTarget(), model.target.wire()) {
		t.Fatal("Live changed native authority, projection, version, or lower requested bounds")
	}
	if !model.liveReady || model.liveEpoch != 0 || !model.knownChanged || !model.selectionStale ||
		model.rows.Len() != 2 || model.metadata != cached || fixture.lists != 0 || fixture.api.stats != 0 ||
		fixture.api.reads != 0 || model.inspectSelection() != nil || model.loadNext() != nil {
		t.Fatal("Ready replaced rows, claimed a baseline, or launched implicit unary work")
	}
}

func TestLiveMaterializesShortSDKPagesWithoutSortingAndPreservesRawSelection(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newReconciliationFixture(t)
	subscription.fragment = 1
	model.table.SetIndex(1, &model.rows)
	model.metadataKey = model.selectedRow().key
	model.metadata = &v1.FilesystemEntry{Metadata: testPreviewMetadata()}
	model.preview = testPreviewContent(t, &v1.FilesystemReadResult{Data: []byte("old preview"), RequestedLength: 11})
	cachedMetadata, cachedPreview := model.metadata, model.preview
	next := readyReconciliation(t, model, subscription)
	next = commitReconciliationFixture(t, model, subscription, next, 7, reconciliationEntries("z10", "z2"))
	if model.rows.at(0).native != "z10" || model.selectedRow().native != "z2" ||
		!slices.Equal(subscription.offsets, []int{0, 1}) || model.liveAdded != 0 || model.liveUpdated != 0 ||
		model.liveRemoved != 0 || model.rows.at(0).change != client.FilesystemDirectoryUnchanged {
		t.Fatal("pane sorted SDK output, skipped a short page, changed selection, or called baseline rows additions")
	}
	key := model.selectedRow().key
	if model.knownChanged || !model.selectionStale || model.metadata != cachedMetadata ||
		model.preview != cachedPreview ||
		fixture.api.stats != 0 ||
		fixture.api.reads != 0 {
		t.Fatal("name commit refreshed selected metadata or preview evidence")
	}
	entries := reconciliationEntries("new", "z10", "z2")
	subscription.events <- reconciliationTestEvent{
		update: &client.FilesystemDirectoryUpdate{
			Kind: client.FilesystemDirectoryUpdateCommitted, Epoch: 9, PreviousEpoch: 7, Added: 1, Updated: 1,
		}, entries: entries,
		changes: []client.FilesystemDirectoryChangeKind{
			client.FilesystemDirectoryAdded, client.FilesystemDirectoryUnchanged, client.FilesystemDirectoryUpdated,
		},
	}
	message := reconciliationCommandMessage(t, next)
	model.acceptReconciliation(&message)
	if model.selectedRow().native != "z2" || model.selectedRow().key != key || model.table.Index() != 2 ||
		model.liveAdded != 1 || model.liveUpdated != 1 || !model.selectionStale ||
		fixture.lists != 0 || fixture.api.stats != 0 || fixture.api.reads != 0 {
		t.Fatal("diff used enumeration ordinal identity or refreshed metadata/content")
	}
	cells := make([]string, 2)
	model.rows.Cells(0, cells)
	if !strings.HasPrefix(cells[0], "+ ") || !strings.HasSuffix(cells[0], " new") {
		t.Fatal("added row lacks a compact change marker")
	}
	model.rows.Cells(2, cells)
	if !strings.HasPrefix(cells[0], "~ ") || !strings.HasSuffix(cells[0], " z2") {
		t.Fatal("updated row lacks a compact change marker")
	}
}

func TestDirectoryCellsDecorateNamesWithoutChangingIdentity(t *testing.T) {
	t.Parallel()
	kinds := []v1.FilesystemEntryType{
		v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE,
		v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_DIRECTORY,
		v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_SYMLINK,
		v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REPARSE_POINT,
		v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_OTHER,
		v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_UNSPECIFIED,
	}
	glyphs := make(map[string]v1.FilesystemEntryType, len(kinds))
	for _, kind := range kinds {
		row := fileRow{
			native: "raw\xff", display: "raw\\xff", match: "raw\\xff", key: "source:raw\xff",
			kind: kind, size: 1024, accessible: true, hasSize: true,
		}
		rows := directoryRows{
			pages:   []directoryPage{{rows: []fileRow{row}}},
			visible: []rowRef{{}},
		}
		cells := make([]string, 2)
		rows.Cells(0, cells)
		glyph, named := strings.CutSuffix(cells[0], " "+row.display)
		if !named || glyph == "" || strings.ContainsAny(glyph, " \t\r\n") || ui.Safe(glyph) != glyph {
			t.Fatalf("%s lacks a printable entry glyph before its unchanged name: %q", kind, cells[0])
		}
		if previous, duplicate := glyphs[glyph]; duplicate {
			t.Fatalf("%s and %s share an entry glyph", previous, kind)
		}
		glyphs[glyph] = kind
		if *rows.at(0) != row || rows.Key(0) != row.key || cells[1] != ui.Bytes(row.size) {
			t.Fatal("cell decoration changed raw names, filtering, identity, or size")
		}
	}
	if entryGlyph(v1.FilesystemEntryType(-1)) != entryGlyph(v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_UNSPECIFIED) {
		t.Fatal("unrecognized entry type lacks the unknown glyph")
	}
}

func TestLiveRejectsSelectedCompletionsAheadOfDirtyOrCommitUIMessage(t *testing.T) {
	t.Parallel()
	for _, kind := range []client.FilesystemDirectoryUpdateKind{
		client.FilesystemDirectoryUpdateDirty, client.FilesystemDirectoryUpdateCommitted,
	} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			t.Parallel()
			model, subscription, _ := newReconciliationFixture(t)
			next := readyReconciliation(t, model, subscription)
			next = commitReconciliationFixture(t, model, subscription, next, 1, reconciliationEntries("z10", "z2"))
			model.metadataKey = model.selectedRow().key
			model.metadata = &v1.FilesystemEntry{Metadata: testPreviewMetadata()}
			model.preview = testPreviewContent(t, &v1.FilesystemReadResult{Data: []byte("cached"), RequestedLength: 6})
			cachedMetadata, cachedPreview := model.metadata, model.preview
			stamp := model.nextEpoch()
			model.metadataID, model.readID = stamp.request, stamp.request
			model.metadataBusy, model.previewBusy = true, true
			payload := []byte("late bytes")
			pending := testPendingPreview(
				t,
				&v1.FilesystemReadResult{Data: payload, RequestedLength: uint32(len(payload))},
			)
			model.readOwner = pending
			subscription.events <- reconciliationTestEvent{
				update:  &client.FilesystemDirectoryUpdate{Kind: kind, Epoch: 2, PreviousEpoch: 1},
				entries: reconciliationEntries("z10", "z2"), changes: make([]client.FilesystemDirectoryChangeKind, 2),
			}
			message := reconciliationCommandMessage(t, next)
			model.acceptMetadata(&metadataMsg{epoch: stamp, key: model.metadataKey, entry: &v1.FilesystemEntry{}})
			model.acceptPreview(&previewMsg{epoch: stamp, key: model.metadataKey, owner: pending})
			if model.metadata != cachedMetadata || model.preview != cachedPreview || pending.Take() != nil ||
				!bytes.Equal(payload, make([]byte, len(payload))) {
				t.Fatal("late completion escaped SDK stale/epoch evidence before its UI message")
			}
			model.acceptReconciliation(&message)
			if !model.selectionStale || model.metadata != cachedMetadata || model.preview != cachedPreview {
				t.Fatal("semantic update refreshed or discarded retained selected evidence")
			}
		})
	}
}

func TestLiveRemovalClearsSelectedOwnedBytesWithoutImplicitInspection(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newReconciliationFixture(t)
	next := readyReconciliation(t, model, subscription)
	next = commitReconciliationFixture(t, model, subscription, next, 1, reconciliationEntries("z10", "z2"))
	model.metadataKey, model.metadata = model.selectedRow().key, &v1.FilesystemEntry{Metadata: testPreviewMetadata()}
	model.preview = testPreviewContent(t, &v1.FilesystemReadResult{Data: []byte("removed bytes"), RequestedLength: 13})
	payload := model.preview.Result().GetData()
	subscription.events <- reconciliationTestEvent{
		update: &client.FilesystemDirectoryUpdate{
			Kind: client.FilesystemDirectoryUpdateCommitted, Epoch: 2, PreviousEpoch: 1, Removed: 1,
		}, entries: reconciliationEntries("z2"), changes: []client.FilesystemDirectoryChangeKind{client.FilesystemDirectoryUnchanged},
	}
	message := reconciliationCommandMessage(t, next)
	model.acceptReconciliation(&message)
	if model.rows.Len() != 1 || model.selectedRow().native != "z2" || model.metadata != nil || model.preview != nil ||
		!bytes.Equal(payload, make([]byte, len(payload))) || fixture.api.stats != 0 || fixture.api.reads != 0 {
		t.Fatal("removed selection retained owned bytes or launched implicit inspection")
	}
}

func TestLiveExplicitEnterInspectsButCommitNeverRefreshesSelectedEvidence(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newReconciliationFixture(t)
	next := readyReconciliation(t, model, subscription)
	next = commitReconciliationFixture(t, model, subscription, next, 1, reconciliationEntries("z10", "z2"))
	inspect := model.inspectSelection()
	if inspect == nil {
		t.Fatal("explicit selection inspection did not schedule a stat")
	}
	message := inspect().(metadataMsg)
	model.acceptMetadata(&message)
	cached := model.metadata
	commitReconciliationFixture(t, model, subscription, next, 2, reconciliationEntries("z10", "z2"))
	if !model.selectionStale || model.metadata != cached || fixture.api.stats != 1 {
		t.Fatal("commit refreshed metadata instead of leaving independently inspected evidence stale")
	}
	command := model.enterSelected()
	if command == nil || model.selectionStale || model.metadata != nil || !model.metadataBusy ||
		fixture.api.stats != 1 {
		t.Fatal("Enter did not explicitly replace stale selected metadata work")
	}
	fresh := command().(metadataMsg)
	model.openAfterStat = false
	model.acceptMetadata(&fresh)
	if model.metadata == nil || model.selectionStale || fixture.api.stats != 2 {
		t.Fatal("new selected epoch did not accept its explicit stat")
	}
}

func TestLiveGapAndLimitRetainRowsUntilExplicitRestartOrNativeExit(t *testing.T) {
	t.Parallel()
	for _, code := range []v1.Code{v1.Code_DATA_GAP, v1.Code_RESYNC_REQUIRED, v1.Code_RESOURCE_EXHAUSTED} {
		t.Run(code.String(), func(t *testing.T) {
			t.Parallel()
			model, subscription, fixture := newReconciliationFixture(t)
			next := readyReconciliation(t, model, subscription)
			next = commitReconciliationFixture(t, model, subscription, next, 1, reconciliationEntries("z10", "z2"))
			subscription.events <- reconciliationTestEvent{err: &client.Error{Code: code, Message: "native source stopped"}}
			message := reconciliationCommandMessage(t, next)
			fileCommandMessages(t, model.acceptReconciliation(&message))
			if model.reconciliation != nil || !model.liveStopped || !model.knownChanged || model.rows.Len() != 2 ||
				model.liveLimited != (code == v1.Code_RESOURCE_EXHAUSTED) {
				t.Fatal("terminal evidence deleted rows, retained attachment, or mislabeled a limit")
			}
			if model.restartBrowsing() != nil || fixture.opens != 1 || fixture.lists != 0 {
				t.Fatal("r after STOPPED implicitly reattached or switched to unary browsing")
			}
			messages := fileCommandMessages(t, model.toggleOrder())
			if model.live || !model.nativeOrder || model.owner == nil || model.owner.native == nil ||
				model.owner.sorted != nil || fixture.opens != 1 || fixture.lists != 1 {
				t.Fatal("S did not explicitly exit Live for the ordinary Native browser")
			}
			for _, page := range messages {
				model.Update(page)
			}
		})
	}
}

func TestLiveRefreshCreatesNewSourceAndWatchSwitchClosesCheapSourceFirst(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newReconciliationFixture(t)
	cheap := newObservationTestSubscription()
	model.observationSource = observationSourceFunc(
		func(context.Context, *v1.FilesystemObserveRequest) (observationSubscription, error) {
			return cheap, nil
		},
	)
	readyObservation(t, model, cheap)
	model.reconciliationSource = reconciliationSourceFunc(func(
		context.Context, *v1.FilesystemObserveRequest,
	) (reconciliationSubscription, error) {
		if cheap.counts().closes != 1 {
			t.Fatal("Live opened before the cheap source closed")
		}
		fixture.opens++
		return subscription, nil
	})
	next := readyReconciliation(t, model, subscription)
	commitReconciliationFixture(t, model, subscription, next, 1, reconciliationEntries("z10", "z2"))
	oldOwner, oldKey := model.reconciliation, model.selectedRow().key
	restarted := newReconciliationTestSubscription()
	model.reconciliationSource = reconciliationSourceFunc(func(
		context.Context, *v1.FilesystemObserveRequest,
	) (reconciliationSubscription, error) {
		closes := subscription.counts().closes
		if closes != 1 {
			t.Fatal("r opened a replacement baseline before closing the old source")
		}
		fixture.opens++
		return restarted, nil
	})
	restarted.events <- reconciliationTestEvent{update: &client.FilesystemDirectoryUpdate{Kind: client.FilesystemDirectoryUpdateReady}}
	ready := reconciliationCommandMessage(t, model.restartBrowsing())
	next = model.acceptReconciliation(&ready)
	if model.reconciliation == oldOwner || oldOwner.ctx.Err() == nil || model.liveEpoch != 0 ||
		model.rows.Len() != 2 || !model.knownChanged || fixture.opens != 2 {
		t.Fatal("r reused a source or discarded old rows before a valid replacement baseline")
	}
	commitReconciliationFixture(t, model, restarted, next, 1, reconciliationEntries("z10", "z2"))
	if model.selectedRow().key == oldKey || model.selectedRow().native != "z10" {
		t.Fatal("new source reused an old source key or lost exact raw selection")
	}
	fileCommandMessages(t, model.toggleReconciliation())
	if !model.liveStopped || model.reconciliation != nil || model.restartBrowsing() != nil || fixture.opens != 2 {
		t.Fatal("explicit stop allowed r to reattach")
	}
}

func TestLiveDisplayRejectsOversizedMembershipWithoutEvictionOrFallback(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newReconciliationFixture(t)
	next := readyReconciliation(t, model, subscription)
	subscription.total = retainedRows + 1
	subscription.events <- reconciliationTestEvent{
		update:  &client.FilesystemDirectoryUpdate{Kind: client.FilesystemDirectoryUpdateCommitted, Epoch: 1},
		entries: reconciliationEntries("one"), changes: []client.FilesystemDirectoryChangeKind{client.FilesystemDirectoryUnchanged},
	}
	message := reconciliationCommandMessage(t, next)
	fileCommandMessages(t, model.acceptReconciliation(&message))
	if !model.liveLimited || !model.liveStopped || model.rows.Len() != 2 || model.rows.evicted ||
		fixture.lists != 0 || fixture.api.stats != 0 || fixture.api.reads != 0 {
		t.Fatal("display overflow partially replaced rows, evicted membership, or silently fell back")
	}
}

func TestLateLiveCommitCannotSurviveNavigationAndSameTargetReturn(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newReconciliationFixture(t)
	next := readyReconciliation(t, model, subscription)
	subscription.events <- reconciliationTestEvent{
		update:  &client.FilesystemDirectoryUpdate{Kind: client.FilesystemDirectoryUpdateCommitted, Epoch: 1},
		entries: reconciliationEntries("late"), changes: []client.FilesystemDirectoryChangeKind{client.FilesystemDirectoryUnchanged},
	}
	late := reconciliationCommandMessage(t, next)
	fileCommandMessages(t, model.showRoots(false))
	model.startDirectory("Explicit return")
	fileCommandMessages(t, model.acceptReconciliation(&late))
	closes := subscription.counts().closes
	if model.live || model.reconciliation != nil || model.rows.Len() != 0 || fixture.opens != 1 || closes != 1 {
		t.Fatal("late commit attached to a new visit of the same target")
	}
}

func TestLiveCanceledSubscribeClosesLateOwnerWithoutReceiving(t *testing.T) {
	t.Parallel()
	started, release := make(chan struct{}), make(chan struct{})
	subscription := newReconciliationTestSubscription()
	owner := newReconciliationOwner(t.Context(), reconciliationSourceFunc(func(
		context.Context, *v1.FilesystemObserveRequest,
	) (reconciliationSubscription, error) {
		close(started)
		<-release
		return subscription, nil
	}), &location{root: testRoot()}, retainedRows, reconciliationStateBytes)
	finished := make(chan error, 1)
	go func() { _, err := owner.receive(); finished <- err }()
	receive(t, started)
	owner.shutdown(1)
	close(release)
	if err := receive(t, finished); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Live subscribe returned %v", err)
	}
	counts := subscription.counts()
	if counts.receives != 0 || counts.closes != 1 {
		t.Fatal("late Live subscription leaked ownership or received after cancellation")
	}
}

func TestLiveReceiveCloseAndPageDoNotWaitForUnaryGate(t *testing.T) {
	t.Parallel()
	model, subscription, _ := newReconciliationFixture(t)
	if err := model.work.acquire(t.Context(), t.Context()); err != nil {
		t.Fatal(err)
	}
	defer model.work.release()
	next := readyReconciliation(t, model, subscription)
	messages := make(chan reconciliationMsg, 1)
	go func() { messages <- next().(reconciliationMsg) }()
	receive(t, subscription.started)
	receive(t, subscription.started)
	if page, err := model.reconciliation.page(0, 0, 0); err != nil || !page.Stale {
		t.Fatal("Page waited for receive or lost pre-baseline stale evidence")
	}
	fileCommandMessages(t, model.toggleReconciliation())
	message := receive(t, messages)
	closes := subscription.counts().closes
	if !errors.Is(message.err, context.Canceled) || closes != 1 || model.reconciliation != nil {
		t.Fatal("Live receive/close waited for unary admission or leaked its source")
	}
}

func TestLiveStatusCountsAndHelpFitExistingViewport(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"SYNCING", "RECONCILED", "STALE", "LIMIT", "STOPPED"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			model := fileViewModel(t, ui.NewTheme(true, true))
			model.live, model.liveReady, model.liveEpoch = true, true, 3
			model.liveAdded, model.liveUpdated, model.liveRemoved = 2, 1, 1
			switch state {
			case "SYNCING":
				model.liveEpoch = 0
			case "STALE":
				model.knownChanged = true
			case "LIMIT":
				model.liveLimited, model.liveStopped = true, true
			case "STOPPED":
				model.liveStopped = true
			}
			for _, size := range [][2]int{{80, 24}, {120, 40}} {
				assertFileViewBounds(t, model, size)
				view := model.View().Content
				if !strings.Contains(view, state) || !strings.Contains(view, "+2 ~1 −1") {
					t.Fatalf("%dx%d hid compact Live status or change counts", size[0], size[1])
				}
			}
		})
	}
	assertLiveHelpBindings(t)
}

func assertLiveHelpBindings(t *testing.T) {
	t.Helper()
	bindings := New(ui.NewTheme(true, true)).Help()
	live, restart, native := false, false, false
	for _, binding := range bindings {
		live = live || binding.Keys == "W" && strings.Contains(binding.Action, "512")
		restart = restart || binding.Keys == "r" && strings.Contains(binding.Action, "active Live")
		native = native || binding.Keys == "S" && strings.Contains(binding.Action, "exit Live to Native")
	}
	if !live || !restart || !native {
		t.Fatal("help omitted explicit Live consent, active-only restart, or Native exit")
	}
}

func TestLiveShortPagesFillBoundedWindowWithoutFragmentEviction(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newReconciliationFixture(t)
	subscription.fragment = 1
	entries := make([]*v1.FilesystemEntry, 0, retainedRows)
	for index := range retainedRows {
		entries = append(entries, reconciliationEntries(fmt.Sprintf("name-%03d", index))...)
	}
	next := readyReconciliation(t, model, subscription)
	commitReconciliationFixture(t, model, subscription, next, 1, entries)
	if model.rows.loaded != retainedRows || model.rows.Len() != retainedRows || len(model.rows.pages) != 1 ||
		model.rows.evicted || model.rows.bytes > retainedBytes || len(subscription.offsets) != retainedRows ||
		subscription.offsets[retainedRows-1] != retainedRows-1 || fixture.lists != 0 || fixture.api.stats != 0 {
		t.Fatal("short SDK pages evicted rows, exceeded the window, or admitted unary enumeration")
	}
}

func TestLiveWatchSwitchRetainsStaleNameCacheAndClosesLiveBeforeCheapAttach(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newReconciliationFixture(t)
	next := readyReconciliation(t, model, subscription)
	commitReconciliationFixture(t, model, subscription, next, 1, reconciliationEntries("z10", "z2"))
	selected := model.selectedRow().key
	model.metadataKey, model.metadata = selected, &v1.FilesystemEntry{Metadata: testPreviewMetadata()}
	model.preview = testPreviewContent(
		t,
		&v1.FilesystemReadResult{Data: []byte("old selected bytes"), RequestedLength: 18},
	)
	payload := model.preview.Result().GetData()
	cheap := newObservationTestSubscription()
	model.observationSource = observationSourceFunc(func(
		_ context.Context, request *v1.FilesystemObserveRequest,
	) (observationSubscription, error) {
		closes := subscription.counts().closes
		if closes != 1 || request.GetContractVersion() != 1 || request.GetReconciliation() != nil {
			t.Fatal("cheap switch attached before Live teardown or requested a baseline")
		}
		return cheap, nil
	})
	cheap.events <- observationTestEvent{batch: observationTestBatch(model.target, true)}
	var ready observationMsg
	for _, message := range fileCommandMessages(t, model.toggleObservation()) {
		if event, ok := message.(observationMsg); ok {
			ready = event
		}
	}
	model.acceptObservation(&ready)
	if model.live || !model.cachedDirectory || model.nativeOrder || model.reconciliation != nil ||
		model.observation == nil || !model.observationReady || !model.knownChanged || !model.selectionStale ||
		model.selectedRow().key != selected || model.rows.Len() != 2 || model.owner != nil ||
		fixture.lists != 0 || fixture.api.stats != 0 || fixture.api.reads != 0 {
		t.Fatal("cheap switch relabeled or discarded cached names, reopened a cursor, or refreshed metadata")
	}
	if coverage := model.coverage(); !strings.Contains(coverage, "CACHED") || strings.Contains(coverage, "indexed") {
		t.Fatal("cheap switch claimed a retained Name index")
	}
	if model.loadNext() != nil {
		t.Fatal("cached names admitted cursor work before explicit r")
	}
	model.table.SetIndex(1, &model.rows)
	if model.inspectSelection() != nil || model.preview != nil || model.metadata != nil ||
		!bytes.Equal(payload, make([]byte, len(payload))) || fixture.api.stats != 0 || fixture.api.reads != 0 {
		t.Fatal("cached selection retained another file's metadata or bytes, or started implicit inspection")
	}
}

func TestLiveNativeCacheKeepsActualOrderUntilFirstBaseline(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newReconciliationFixture(t)
	model.nativeOrder = true
	readyReconciliation(t, model, subscription)
	if !model.nativeOrder || model.rows.at(0).native != "z10" {
		t.Fatal("starting Live relabeled or reordered old Native rows before a baseline")
	}
	cheap := newObservationTestSubscription()
	model.observationSource = observationSourceFunc(func(
		context.Context, *v1.FilesystemObserveRequest,
	) (observationSubscription, error) {
		return cheap, nil
	})
	cheap.events <- observationTestEvent{batch: observationTestBatch(model.target, true)}
	fileCommandMessages(t, model.toggleObservation())
	if model.live || !model.nativeOrder || !model.cachedDirectory || fixture.lists != 0 {
		t.Fatal("pre-baseline cheap switch invented Name ordering or launched a scan")
	}
}

func TestLiveChangedSelectionWipesOldPreviewWhileSDKStateIsStale(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newReconciliationFixture(t)
	next := readyReconciliation(t, model, subscription)
	next = commitReconciliationFixture(t, model, subscription, next, 1, reconciliationEntries("z10", "z2"))
	model.metadataKey, model.metadata = model.selectedRow().key, &v1.FilesystemEntry{Metadata: testPreviewMetadata()}
	model.preview = testPreviewContent(
		t,
		&v1.FilesystemReadResult{Data: []byte("old selected bytes"), RequestedLength: 18},
	)
	payload := model.preview.Result().GetData()
	subscription.events <- reconciliationTestEvent{update: &client.FilesystemDirectoryUpdate{
		Kind: client.FilesystemDirectoryUpdateDirty, Epoch: 1,
	}}
	message := reconciliationCommandMessage(t, next)
	model.acceptReconciliation(&message)
	model.table.SetIndex(1, &model.rows)
	if model.inspectSelection() != nil || model.preview != nil || model.metadata != nil ||
		!bytes.Equal(payload, make([]byte, len(payload))) || fixture.api.stats != 0 || fixture.api.reads != 0 {
		t.Fatal("stale new selection displayed old selected bytes or implicitly inspected metadata")
	}
}

func TestLiveOwnerSnapshotsOpaqueTargetAndHardBounds(t *testing.T) {
	t.Parallel()
	target := location{root: testRoot(), components: []component{{native: string([]byte{255, 'd'}), display: "same"}}}
	expected := target.wire()
	subscription := newReconciliationTestSubscription()
	var request *v1.FilesystemObserveRequest
	owner := newReconciliationOwner(t.Context(), reconciliationSourceFunc(func(
		_ context.Context, received *v1.FilesystemObserveRequest,
	) (reconciliationSubscription, error) {
		request = received
		return subscription, nil
	}), &target, retainedRows+1, reconciliationStateBytes+1)
	target.components[0] = component{native: "changed", display: "same"}
	target.root.Reference.Generation = "changed-generation"
	target.root.NameEncoding = v1.FilesystemNameEncoding_FILESYSTEM_NAME_ENCODING_WINDOWS_UTF16LE
	subscription.events <- reconciliationTestEvent{update: &client.FilesystemDirectoryUpdate{Kind: client.FilesystemDirectoryUpdateReady}}
	if _, err := owner.receive(); err != nil {
		t.Fatal(err)
	}
	options := request.GetReconciliation()
	if !proto.Equal(request.GetTarget(), expected) || !proto.Equal(owner.target.wire(), expected) ||
		options.GetMaxEntries() != retainedRows || options.GetMaxStateBytes() != reconciliationStateBytes ||
		sameLocation(&owner.target, &target) {
		t.Fatal("Live followed mutable display/target data or raised hard display bounds")
	}
	fileCommandMessages(t, owner.shutdown(1))
}

func TestStoppedLiveRestartsOnlyWithExplicitWAndKeepsRowsUntilNewBaseline(t *testing.T) {
	t.Parallel()
	model, subscription, fixture := newReconciliationFixture(t)
	next := readyReconciliation(t, model, subscription)
	next = commitReconciliationFixture(t, model, subscription, next, 1, reconciliationEntries("z10", "z2"))
	oldKey := model.selectedRow().key
	subscription.events <- reconciliationTestEvent{err: &client.Error{Code: v1.Code_DATA_GAP}}
	gap := reconciliationCommandMessage(t, next)
	fileCommandMessages(t, model.acceptReconciliation(&gap))
	if model.restartBrowsing() != nil || fixture.opens != 1 {
		t.Fatal("stopped Live admitted an r reattachment")
	}
	restarted := newReconciliationTestSubscription()
	model.reconciliationSource = reconciliationSourceFunc(func(
		context.Context, *v1.FilesystemObserveRequest,
	) (reconciliationSubscription, error) {
		fixture.opens++
		return restarted, nil
	})
	next = readyReconciliation(t, model, restarted)
	if fixture.opens != 2 || model.liveStopped || model.liveEpoch != 0 || model.rows.Len() != 2 ||
		!model.knownChanged || !model.selectionStale || model.selectedRow().key != oldKey {
		t.Fatal("W restart cleared retained evidence before a replacement baseline")
	}
	commitReconciliationFixture(t, model, restarted, next, 1, reconciliationEntries("z10", "z2"))
	if model.knownChanged || model.selectedRow().key == oldKey || model.selectedRow().native != "z10" ||
		fixture.lists != 0 || fixture.api.stats != 0 || fixture.api.reads != 0 {
		t.Fatal("new source baseline reused old identity or admitted a fallback scan")
	}
}
