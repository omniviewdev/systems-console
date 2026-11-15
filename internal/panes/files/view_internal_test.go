package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func fileViewModel(t *testing.T, theme *ui.Theme) *Model {
	t.Helper()
	model := New(theme)
	root := testRoot()
	root.Source = "native\x1b]52;remote\x07"
	model.roots.roots = []*v1.FilesystemRoot{root}
	model.target = &location{root: root, components: []component{{native: "workspace", display: "workspace"}}}
	model.picker, model.status = false, ""
	model.table = fileTable()
	entries := make([]*v1.FilesystemEntry, 100)
	for index := range entries {
		size, mode := uint64(1000+index), uint32(0o644)
		name := fmt.Sprintf("entry-%03d.txt", index)
		if index == len(entries)-1 {
			name = "last.txt"
		}
		entries[index] = &v1.FilesystemEntry{
			Name: []byte(name), DisplayName: name, AccessibleName: true,
			Type: v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE,
			Metadata: &v1.FilesystemMetadata{
				Size: &size, UnixMode: &mode,
				Modified: &v1.FilesystemTimestamp{Seconds: 1700000000},
				Identity: []byte("opaque-native-object"), Revision: []byte("opaque-weak-revision"),
			},
		}
	}
	if !model.rows.add(entries, 1, 0, "") {
		t.Fatal("view fixture exceeded the retained native page bound")
	}
	model.table.Sync(&model.rows)
	model.Resize(118, 37)
	model.table.SetIndex(len(entries)-1, &model.rows)
	model.metadataKey, model.metadata = model.table.Selected(), entries[len(entries)-1]
	model.pageNumber, model.observed, model.eof = 1, uint64(len(entries)), true
	return model
}

type fileViewState struct {
	set  func(*testing.T, *Model)
	name string
}

func fileViewStates() []fileViewState {
	return []fileViewState{
		{name: "directory", set: func(*testing.T, *Model) {}},
		{name: "text-preview", set: func(t *testing.T, model *Model) {
			model.preview = testPreviewContent(t, &v1.FilesystemReadResult{
				Data:            []byte("visible preview line\nnext\x1b]52;remote\x07\n世界\n"),
				RequestedLength: previewBytes, Eof: true,
			})
		}},
		{name: "hex-preview", set: func(t *testing.T, model *Model) {
			model.preview = testPreviewContent(t, &v1.FilesystemReadResult{
				Data: bytes.Repeat([]byte{0, 255, 27}, 64), RequestedLength: 192,
			})
			model.previewHex = true
		}},
		{name: "preview-error", set: func(_ *testing.T, model *Model) {
			model.previewErr = errors.New("permission denied\x1b]52;remote\x07")
		}},
		{
			name: "metadata-loading",
			set:  func(_ *testing.T, model *Model) { model.metadata, model.metadataBusy = nil, true },
		},
		{name: "details", set: func(_ *testing.T, model *Model) { model.showDetails = true }},
		{name: "filter", set: func(_ *testing.T, model *Model) { model.editingFilter, model.filter = true, "entry" }},
		{name: "empty-directory", set: func(_ *testing.T, model *Model) {
			model.rows, model.metadata = directoryRows{}, nil
			model.table.Sync(&model.rows)
		}},
		{name: "loading-directory", set: func(_ *testing.T, model *Model) {
			model.rows, model.metadata, model.loading = directoryRows{}, nil, true
			model.table.Sync(&model.rows)
		}},
		{name: "stale-directory", set: func(_ *testing.T, model *Model) {
			model.restart, model.status = true, "permission denied · r restart"
		}},
		{name: "roots", set: func(_ *testing.T, model *Model) {
			model.picker, model.table = true, rootTable()
			model.table.Sync(&model.roots)
		}},
		{name: "loading-roots", set: func(_ *testing.T, model *Model) {
			model.picker, model.loading, model.roots = true, true, rootRows{}
			model.table = rootTable()
		}},
		{name: "disconnected", set: func(_ *testing.T, model *Model) {
			model.picker, model.roots = true, rootRows{}
			model.table = rootTable()
		}},
		{name: "root-error", set: func(_ *testing.T, model *Model) {
			model.picker, model.restart, model.roots = true, true, rootRows{}
			model.table, model.status = rootTable(), "permission denied · r retry"
		}},
	}
}

func TestFileViewsFillAllocatedBounds(t *testing.T) {
	t.Parallel()
	for _, noColor := range []bool{true, false} {
		for _, state := range fileViewStates() {
			t.Run(fmt.Sprintf("%s/noColor=%t", state.name, noColor), func(t *testing.T) {
				t.Parallel()
				checkFileViewState(t, state, noColor)
			})
		}
	}
}

func checkFileViewState(t *testing.T, state fileViewState, noColor bool) {
	t.Helper()
	model := fileViewModel(t, ui.NewTheme(true, noColor))
	state.set(t, model)
	for _, size := range [][2]int{{78, 21}, {118, 37}, {240, 40}, {360, 40}, {510, 40}, {60, 16}, {40, 12}, {26, 7}, {15, 4}, {1, 1}, {0, 0}} {
		assertFileViewBounds(t, model, size)
	}
}

func assertFileViewBounds(t *testing.T, model *Model, size [2]int) {
	t.Helper()
	model.Resize(size[0], size[1])
	view := model.View().Content
	if size[0] == 0 || size[1] == 0 {
		if view != "" {
			t.Fatal("zero allocation rendered cells")
		}
		return
	}
	assertFileViewRows(t, view, size)
	if strings.Contains(view, "\x1b]52;remote") || strings.ContainsRune(view, '\a') {
		t.Fatal("remote name, backend, error, or content became a terminal control")
	}
}

func assertFileViewRows(t *testing.T, view string, size [2]int) {
	t.Helper()
	lines := strings.Split(view, "\n")
	if len(lines) != size[1] {
		t.Fatalf("%dx%d rendered %d rows", size[0], size[1], len(lines))
	}
	for index, line := range lines {
		if width := ansi.StringWidth(line); width != size[0] {
			t.Fatalf("%dx%d row %d rendered %d cells", size[0], size[1], index, width)
		}
	}
}

func TestFileResizeKeepsSelectionAndAdjacentPreviewVisible(t *testing.T) {
	t.Parallel()
	model := fileViewModel(t, ui.NewTheme(true, true))
	selected := model.table.Selected()
	model.preview = testPreviewContent(t, &v1.FilesystemReadResult{
		Data: []byte("visible preview line\nnext line\n"), RequestedLength: 31, Eof: true,
	})
	for _, size := range [][2]int{{118, 37}, {78, 21}, {40, 12}, {78, 21}} {
		model.Resize(size[0], size[1])
		if model.table.Selected() != selected ||
			!strings.Contains(model.table.View(model.theme, &model.rows), "last.txt") {
			t.Fatal("resize lost or scrolled the selected native row out of its allocated list")
		}
		if size[0] >= splitPaneWidth {
			layout := model.dimensions()
			if layout.listHeight != layout.detailHeight || layout.detailWidth == 0 {
				t.Fatal("wide directory and preview do not share an adjacent allocation")
			}
			if !strings.Contains(model.View().Content, "visible preview line") {
				t.Fatal("wide layout clipped the first visible content row")
			}
		} else if !strings.Contains(model.View().Content, "visible preview line") {
			t.Fatal("compact stacked layout hid the explicitly opened preview")
		}
	}
}

type selectionReadAPI struct {
	filesystemAPI

	lastStat   *v1.FilesystemTarget
	lastRead   *v1.FilesystemReadRequest
	lastResult *v1.FilesystemReadResult
	stats      int
	reads      int
}

func (api *selectionReadAPI) FilesystemStat(
	_ context.Context,
	target *v1.FilesystemTarget,
) (*v1.FilesystemEntry, error) {
	api.stats++
	api.lastStat = target
	metadata := testPreviewMetadata()
	size := uint64(42)
	metadata.Size = &size
	return &v1.FilesystemEntry{
		Type:     v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE,
		Metadata: metadata,
	}, nil
}

func (api *selectionReadAPI) FilesystemRead(
	_ context.Context,
	request *v1.FilesystemReadRequest,
) (*v1.FilesystemReadResult, error) {
	api.reads++
	api.lastRead = request
	payload := []byte("explicit preview")
	payload = payload[:min(len(payload), int(request.GetLength()))]
	api.lastResult = testPreviewResult(request, payload)
	return api.lastResult, nil
}

func TestFileSelectionAndResizeNeverReadContent(t *testing.T) {
	t.Parallel()
	for _, allowed := range []bool{false, true} {
		t.Run(fmt.Sprintf("content-grant=%t", allowed), func(t *testing.T) {
			t.Parallel()
			model, api := selectionReadModel(t, allowed)
			assertMetadataOnlySelection(t, model, api)
			assertExplicitSelectionPreview(t, model, api, allowed)
		})
	}
}

func selectionReadModel(t *testing.T, allowed bool) (*Model, *selectionReadAPI) {
	t.Helper()
	api := &selectionReadAPI{}
	model := New(ui.NewTheme(true, true))
	root := testRoot()
	root.ContentReadAllowed = allowed
	model.api, model.sessionCtx, model.viewCtx = api, t.Context(), t.Context()
	model.active, model.sessionEpoch, model.picker = true, 1, false
	model.target, model.table = &location{root: root}, fileTable()
	t.Cleanup(func() {
		if command := model.Close(); command != nil {
			command()
		}
	})
	entries := []*v1.FilesystemEntry{
		{Name: []byte("first.txt"), DisplayName: "first.txt", AccessibleName: true},
		{Name: []byte{255}, DisplayName: "selected.txt", AccessibleName: true},
	}
	if !model.rows.add(entries, 1, 0, "") {
		t.Fatal("selection fixture exceeded its page bound")
	}
	model.table.Sync(&model.rows)
	model.Resize(78, 21)
	return model, api
}

func assertMetadataOnlySelection(t *testing.T, model *Model, api *selectionReadAPI) {
	t.Helper()
	inspect := model.key(tea.KeyPressMsg{Code: tea.KeyDown})
	if inspect == nil {
		t.Fatal("selection did not inspect native metadata")
	}
	if _, command := model.Update(inspect()); command != nil {
		t.Fatal("metadata-only selection scheduled extra work")
	}
	model.Resize(118, 37)
	model.key(tea.KeyPressMsg{Code: 'i'})
	model.View()
	model.key(tea.KeyPressMsg{Code: 'i'})
	if api.stats != 1 || api.reads != 0 || model.CapturesInput() {
		t.Fatal("selection, resize, or details read content or captured global keys")
	}
	if !model.selectedRow().hasSize || model.selectedRow().size != 42 {
		t.Fatal("inspected size did not reach its native directory row")
	}
	assertSelectedNativeTarget(t, api.lastStat)
}

func assertSelectedNativeTarget(t *testing.T, target *v1.FilesystemTarget) {
	t.Helper()
	components := target.GetPath().GetComponents()
	if len(components) != 1 || !bytes.Equal(components[0], []byte{255}) {
		t.Fatal("request looked up the display label instead of exact native bytes")
	}
}

func assertExplicitSelectionPreview(t *testing.T, model *Model, api *selectionReadAPI, allowed bool) {
	t.Helper()
	inspect := model.key(tea.KeyPressMsg{Code: tea.KeyEnter})
	if inspect == nil {
		t.Fatal("explicit open did not inspect fresh metadata")
	}
	_, read := model.Update(inspect())
	if !allowed {
		if read != nil || api.reads != 0 {
			t.Fatal("denied content grant produced a read")
		}
		return
	}
	assertSelectionPreviewRead(t, model, api, read)
}

func assertSelectionPreviewRead(t *testing.T, model *Model, api *selectionReadAPI, read tea.Cmd) {
	t.Helper()
	if read == nil || api.reads != 0 {
		t.Fatal("explicit preview failed to schedule one read")
	}
	model.Update(read())
	if api.stats != 2 || api.reads != 1 || model.preview == nil {
		t.Fatal("explicit preview did not complete exactly one bounded content request")
	}
	if api.lastRead.GetLength() > previewBytes ||
		!bytes.Equal(api.lastRead.GetExpectedRevision(), testPreviewMetadata().GetRevision()) {
		t.Fatal("preview lost its byte bound or observed revision")
	}
	assertSelectedNativeTarget(t, api.lastRead.GetTarget())
}

func TestTextPreviewUsesAvailableCells(t *testing.T) {
	t.Parallel()
	payload := []byte(strings.Repeat("readable preview ", 8))
	lines := textLines(payload, 0, 29, 20)
	if len(lines) == 0 || ansi.StringWidth(lines[0]) != 29 || strings.Join(lines, "") != string(payload) {
		t.Fatal("text preview wasted its width or dropped content while wrapping")
	}
}

func TestTextPreviewKeepsEmojiAndEscapesWithinItsCells(t *testing.T) {
	t.Parallel()
	payload := []byte(strings.Repeat("1️⃣ ♥️ 世界 é ", 12))
	lines := textLines(payload, 0, 29, 100)
	if strings.Join(lines, "") != string(payload) {
		t.Fatal("Unicode preview dropped native bytes while wrapping")
	}
	for _, line := range lines {
		if ansi.StringWidth(line) > 29 {
			t.Fatal("emoji presentation widened a preview past its pane")
		}
	}
}
