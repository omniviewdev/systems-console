package files

import (
	"context"
	"fmt"
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
)

func TestInvalidatedSelectionCannotStartPreviewRanges(t *testing.T) {
	t.Parallel()
	for _, terminal := range []bool{false, true} {
		t.Run(fmt.Sprintf("terminal=%t", terminal), func(t *testing.T) {
			t.Parallel()
			model, subscription, fixture := newObservationFixture(t)
			next := readyObservation(t, model, subscription)
			model.target.root.ContentReadAllowed = true
			model.target.root.ContentReadSupported = true
			model.readBound = previewBytes
			model.metadataKey = model.rows.at(0).key
			model.metadata = &v1.FilesystemEntry{
				Type:     v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE,
				Metadata: testPreviewMetadata(),
			}
			model.selectCtx, model.selectCancel = context.WithCancel(model.viewCtx)
			model.preview = testPreviewContent(t, &v1.FilesystemReadResult{
				Offset: previewBytes, Data: []byte("cached range"), RequestedLength: 12,
			})
			cached := model.preview
			event := observationTestEvent{batch: observationTestBatch(model.target, false)}
			if terminal {
				event = observationTestEvent{err: &client.Error{Code: v1.Code_RESYNC_REQUIRED}}
			}
			subscription.events <- event
			message := next().(observationMsg)
			model.acceptObservation(&message)
			if !model.selectionStale || model.selectCtx != nil {
				t.Fatal("native invalidation retained a current selection context")
			}
			metadataKey := model.metadataKey
			if model.inspectSelection() != nil || model.enterSelected() != nil || model.metadataKey != metadataKey {
				t.Fatal("stale selection admitted metadata work or invalidated its cached target")
			}
			requireInvalidatedRangesBlocked(t, model)
			if model.startPreview(0) != nil || model.readOwner != nil || model.preview != cached ||
				fixture.api.reads != 0 {
				t.Fatal("invalidated selection started content work or discarded retained stale evidence")
			}
		})
	}
}

func requireInvalidatedRangesBlocked(t *testing.T, model *Model) {
	t.Helper()
	for _, direction := range []int{-1, 1} {
		if model.shiftRange(direction) != nil {
			t.Fatal("stale cached preview admitted another range")
		}
	}
}
