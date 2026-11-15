package files

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/ui"
)

type sortedViewAPI struct {
	*directoryScript

	stats int
	reads int
}

func (api *sortedViewAPI) FilesystemStat(
	_ context.Context, target *v1.FilesystemTarget,
) (*v1.FilesystemEntry, error) {
	api.stats++
	parts := target.GetPath().GetComponents()
	return &v1.FilesystemEntry{
		Name: bytes.Clone(parts[len(parts)-1]), Type: v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE,
		AccessibleName: true, Metadata: &v1.FilesystemMetadata{},
	}, nil
}

func (api *sortedViewAPI) FilesystemRead(
	context.Context, *v1.FilesystemReadRequest,
) (*v1.FilesystemReadResult, error) {
	api.reads++
	return nil, fmt.Errorf("unexpected content read")
}

func newSortedViewModel(t *testing.T, api filesystemAPI) *Model {
	t.Helper()
	model := New(ui.NewTheme(true, true))
	model.api, model.sessionCtx = api, t.Context()
	model.active, model.picker, model.sessionEpoch = true, false, 17
	target := location{
		root: testRoot(), components: []component{{native: string([]byte{0xfe, 'd'}), display: "granted parent"}},
	}
	model.target = &target
	model.history, model.historyIndex = []historyEntry{{target: target.clone()}}, 0
	model.Resize(120, 40)
	t.Cleanup(func() {
		if cleanup := model.Close(); cleanup != nil {
			cleanup()
		}
	})
	return model
}

func acceptSortedViewPage(t *testing.T, model *Model) {
	t.Helper()
	page, err := model.owner.fetch(model.viewCtx)
	command := model.acceptPage(&pageMsg{
		owner: model.owner, page: page, err: err,
		epoch: epoch{session: model.sessionEpoch, view: model.viewEpoch, request: model.listID},
	})
	if command != nil {
		model.Update(command())
	}
}

func TestFilesDefaultNameOrderIsGlobalAndNativeToggleStreams(t *testing.T) {
	t.Parallel()
	first := make([]*v1.FilesystemEntry, pageEntries)
	for index := range first {
		name := fmt.Sprintf("item%d", pageEntries+1-index)
		first[index] = &v1.FilesystemEntry{Name: []byte(name), DisplayName: name, AccessibleName: true}
	}
	last := []*v1.FilesystemEntry{
		{Name: []byte("item1"), DisplayName: "item1", AccessibleName: true},
		{Name: []byte("item0"), DisplayName: "item0", AccessibleName: true},
	}
	calls := 0
	api := &sortedViewAPI{directoryScript: &directoryScript{
		list: func(_ context.Context, request *v1.FilesystemListRequest) (*v1.FilesystemListResult, error) {
			calls++
			if request.GetTarget().GetRoot().GetId() != "explicit" ||
				request.GetTarget().GetRoot().GetGeneration() != "broker-session" ||
				!bytes.Equal(
					request.GetTarget().GetPath().GetComponents()[0],
					[]byte{0xfe, 'd'},
				) || request.GetIncludeMetadata() {
				t.Errorf("sorting changed native authority or requested per-entry metadata: %v", request)
			}
			switch request.GetCursor() {
			case "":
				return &v1.FilesystemListResult{Entries: first, NextCursor: "one"}, nil
			case "one":
				return &v1.FilesystemListResult{Entries: last, NextCursor: "two"}, nil
			default:
				return &v1.FilesystemListResult{EndOfDirectory: true}, nil
			}
		},
		close: func(context.Context, *v1.FilesystemCloseRequest) error { return nil },
	}}
	model := newSortedViewModel(t, api)
	checkDefaultNameIndex(t, model, api, &calls)
	checkNativeOrderToggle(t, model, api, &calls)
}

func checkDefaultNameIndex(t *testing.T, model *Model, api *sortedViewAPI, calls *int) {
	t.Helper()
	command := model.startDirectory("Opening")
	if command == nil || *calls != 0 || model.nativeOrder || model.owner.sorted == nil {
		t.Fatal("Files did not default to a lazy SDK global name index")
	}
	_, inspect := model.Update(command())
	if inspect != nil {
		model.Update(inspect())
	}
	if *calls != 3 || model.rows.Len() != pageEntries || model.rows.at(0).native != "item0" ||
		model.rows.at(pageEntries-1).native != "item127" || model.indexTotal != pageEntries+2 ||
		model.indexBytes == 0 || model.eof || api.stats != 1 || api.reads != 0 {
		t.Fatalf("default global first page: calls=%d rows=%d indexed=%d stats=%d reads=%d",
			*calls, model.rows.Len(), model.indexTotal, api.stats, api.reads)
	}
	if coverage := model.coverage(); !strings.Contains(coverage, "Name") || !strings.Contains(coverage, "130 indexed") {
		t.Fatalf("global coverage hides completed index: %q", coverage)
	}
}

func checkNativeOrderToggle(t *testing.T, model *Model, api *sortedViewAPI, calls *int) {
	t.Helper()
	model.table.SetIndex(64, &model.rows)
	selected := model.selectedRow().native
	old := model.owner
	model.key(tea.KeyPressMsg{Code: 'S', Text: "S"})
	if !model.nativeOrder || model.owner.native == nil || model.owner.sorted != nil {
		t.Fatal("S did not explicitly select the real native streaming constructor")
	}
	old.shutdown(model.sessionEpoch)()
	*calls = 0
	acceptSortedViewPage(t, model)
	if *calls != 1 || model.rows.at(0).native != "item129" || model.eof || model.indexTotal != 0 ||
		model.selectedRow().native != selected || api.reads != 0 {
		t.Fatalf("Native mode did not stream one page or preserve exact selection: calls=%d selected=%q",
			*calls, model.selectedRow().native)
	}
	if coverage := model.coverage(); !strings.Contains(coverage, "Native") || strings.Contains(coverage, "indexed") {
		t.Fatalf("native coverage fabricates an index: %q", coverage)
	}
}

func TestFilesNameLimitOffersNativeWithoutSilentFallback(t *testing.T) {
	t.Parallel()
	calls, closes := 0, 0
	api := &sortedViewAPI{directoryScript: &directoryScript{
		list: func(context.Context, *v1.FilesystemListRequest) (*v1.FilesystemListResult, error) {
			calls++
			return &v1.FilesystemListResult{
				Entries: []*v1.FilesystemEntry{
					{Name: []byte("z"), DisplayName: "z", AccessibleName: true},
					{Name: []byte("a"), DisplayName: "a", AccessibleName: true},
				}, NextCursor: "limited-token",
			}, nil
		},
		close: func(ctx context.Context, request *v1.FilesystemCloseRequest) error {
			closes++
			if ctx != t.Context() || request.GetCursor() != "limited-token" {
				t.Errorf("limited index disposal = %v", request)
			}
			return nil
		},
	}}
	model := newSortedViewModel(t, api)
	model.startDirectory("Opening")
	unused := model.owner
	unused.shutdown(model.sessionEpoch)()
	sorted, err := client.NewFilesystemSortedDirectory(model.sessionCtx, api, &v1.FilesystemListRequest{
		Target: model.target.wire(), Limit: pageEntries,
	}, client.FilesystemSortBounds{MaxEntries: 1})
	if err != nil {
		t.Fatal(err)
	}
	model.owner = &cursorOwner{sessionCtx: model.sessionCtx, directory: sorted, sorted: sorted, work: model.work}
	acceptSortedViewPage(t, model)
	if !model.restart || model.rows.loaded != 0 || model.nativeOrder || calls != 1 || closes != 1 ||
		!strings.Contains(model.status, "S Native") || !strings.Contains(model.status, "entry limit") {
		t.Fatalf(
			"limit hid partial sorting or silently fell back: calls=%d closes=%d status=%q",
			calls,
			closes,
			model.status,
		)
	}
	if !strings.Contains(model.View().Content, "S for Native") {
		t.Fatal("empty name-index error does not visibly offer streaming mode")
	}
	old := model.owner
	model.key(tea.KeyPressMsg{Code: 'S', Text: "S"})
	old.shutdown(model.sessionEpoch)()
	acceptSortedViewPage(t, model)
	if !model.nativeOrder || model.restart || calls != 2 || model.rows.loaded != 2 || model.rows.at(0).native != "z" {
		t.Fatalf("explicit native recovery = order %q, calls %d, rows %d, status %q",
			model.orderName(), calls, model.rows.loaded, model.status)
	}
}

func TestFilesNamePagesKeepPresentationWindowBounded(t *testing.T) {
	t.Parallel()
	calls := 0
	api := &sortedViewAPI{directoryScript: &directoryScript{
		list: func(context.Context, *v1.FilesystemListRequest) (*v1.FilesystemListResult, error) {
			first := calls * pageEntries
			entries := make([]*v1.FilesystemEntry, pageEntries)
			for index := range entries {
				name := fmt.Sprintf("item%d", (retainedPages+1)*pageEntries-1-first-index)
				entries[index] = &v1.FilesystemEntry{Name: []byte(name), DisplayName: name, AccessibleName: true}
			}
			calls++
			page := &v1.FilesystemListResult{Entries: entries, EndOfDirectory: calls == retainedPages+1}
			if !page.GetEndOfDirectory() {
				page.NextCursor = "next"
			}
			return page, nil
		},
		close: func(context.Context, *v1.FilesystemCloseRequest) error { return nil },
	}}
	model := newSortedViewModel(t, api)
	model.startDirectory("Opening")
	for page := range retainedPages + 1 {
		if page > 0 {
			model.loadNext()
		}
		acceptSortedViewPage(t, model)
		if len(model.rows.pages) > retainedPages || model.rows.loaded > retainedRows ||
			model.rows.bytes > retainedBytes {
			t.Fatal("SDK index expanded Console presentation-row retention")
		}
	}
	if !model.eof || !model.rows.evicted || model.rows.at(0).native != "item128" ||
		model.rows.at(model.rows.Len()-1).native != "item639" || model.indexTotal != 640 || calls != retainedPages+1 {
		t.Fatalf("sorted loaded-window coverage = %q, native calls %d", model.coverage(), calls)
	}
}

func TestFilesWideLayoutAllocatesUsefulInspectorAndAllColumns(t *testing.T) {
	t.Parallel()
	model := fileViewModel(t, ui.NewTheme(true, true))
	for _, width := range []int{240, 360, 510} {
		model.Resize(width, 40)
		layout := model.dimensions()
		if model.width != width || layout.listWidth+layout.detailWidth+layout.navigator+2*paneGap != width ||
			layout.detailWidth != min(
				maximumDetailWidth,
				(width-navigatorWidth-paneGap)*detailWidthNumerator/detailWidthDivisor,
			) {
			t.Fatalf("%d-column allocation leaves dead width or a narrow inspector: %+v", width, layout)
		}
		assertFileViewRows(t, model.View().Content, [2]int{width, 40})
	}
}

func TestFilesStructuredHelpIncludesOrderAndAuthorityBoundaries(t *testing.T) {
	t.Parallel()
	bindings := New(ui.NewTheme(true, true)).Help()
	foundOrder, foundFilter := false, false
	for _, binding := range bindings {
		if binding.Keys == "" || binding.Action == "" || binding.Group == "" {
			t.Fatalf("incomplete structured Files help binding: %+v", binding)
		}
		if binding.Keys == "S" && strings.Contains(binding.Action, "Name / streaming Native") {
			foundOrder = true
		}
		if binding.Keys == "/" && strings.Contains(binding.Action, "loaded names only") {
			foundFilter = true
		}
	}
	if !foundOrder || !foundFilter {
		t.Fatal("structured Files help hides order toggle or loaded-only filter semantics")
	}
}

func TestFilesNameIndexChargeUsesOnlyNonnegativeBytes(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name       string
		charged    string
		indexBytes int
	}{
		{name: "negative", charged: "unknown", indexBytes: -1},
		{name: "zero", charged: ui.Bytes(0), indexBytes: 0},
		{name: "positive", charged: ui.Bytes(1024), indexBytes: 1024},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model := New(ui.NewTheme(true, true))
			model.indexBytes = test.indexBytes
			lines := model.inspectionLines(nil)
			if !strings.Contains(strings.Join(lines, "\n"), "· "+test.charged+" charged") {
				t.Fatalf("index byte charge %d rendered without a checked value: %q", test.indexBytes, lines)
			}
		})
	}
}
