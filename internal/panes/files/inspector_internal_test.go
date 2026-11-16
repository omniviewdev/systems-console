package files

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestFileInspectorAlignsMetadataFields(t *testing.T) {
	t.Parallel()
	model := fileViewModel(t, ui.NewTheme(true, true))
	size, mode, uid, gid, links := uint64(4096), uint32(0o640), uint32(501), uint32(20), uint64(2)
	metadata := model.metadata.GetMetadata()
	metadata.Size, metadata.UnixMode = &size, &mode
	metadata.Uid, metadata.Gid, metadata.Links = &uid, &gid, &links
	want := []string{
		"last.txt",
		"Kind        file",
		"Size        4.0 KiB",
		"Mode        rw-r----- (640)",
		"Modified    2023-11-14 22:13Z",
		"Owner       501:20",
		"Links       2",
	}
	if got := model.metadataLines(); !slices.Equal(got, want) {
		t.Fatalf("metadata columns = %q; want %q", got, want)
	}
	if model.metadataSummaryHeight() != len(want) {
		t.Fatal("preview allocation disagrees with available metadata fields")
	}
	metadata.Gid, metadata.Links = nil, nil
	uid = 0
	if got := strings.Join(model.metadataLines(), "\n"); !strings.Contains(got, "Owner       0:—") ||
		strings.Contains(got, "Links") {
		t.Fatalf("missing owner evidence became zero or omitted fields became present: %q", got)
	}
	metadata.Uid, metadata.Gid, metadata.Links = nil, &gid, &links
	links = 0
	if got := strings.Join(model.metadataLines(), "\n"); !strings.Contains(got, "Owner       —:20") ||
		!strings.Contains(got, "Links       0") {
		t.Fatalf("partial owner or explicit zero links lost native presence: %q", got)
	}
}

func TestFileInspectorEscapesValuesBeforeLocalStyles(t *testing.T) {
	t.Parallel()
	model := fileViewModel(t, ui.NewTheme(true, false))
	const remote = "remote\x1b]52;remote\x07\x1b[2J\nvalue"
	model.selectedRow().display = remote
	model.target.root.Reference.Id = remote
	model.target.root.Reference.Generation = remote
	model.target.root.Source = remote
	model.target.root.ContentReadAllowed = false
	model.target.root.ContentReadReason = remote
	model.selectionStale, model.showDetails = true, true
	model.metadataErr = errors.New(remote)
	lines := model.inspectionLines(model.metadataLines())
	view := model.detailLines(lines, 120)
	if strings.Count(view, "\n") != len(lines)-1 {
		t.Fatal("remote value injected inspector rows")
	}
	assertInspectorSafeStyles(t, model, view)
	if !strings.Contains(view, model.theme.Warning.Render("STALE")) ||
		!strings.Contains(view, model.theme.Dim.Render("Kind        ")) {
		t.Fatal("inspector escaped or discarded trusted warning and label styles")
	}
	model.table = rootTable()
	model.table.Sync(&model.roots)
	rootView := model.rootDetails(paneLayout{detailWidth: 122, detailHeight: 30})
	assertInspectorSafeStyles(t, model, rootView)
	if !strings.Contains(rootView, model.theme.Dim.Render("Backend     ")) ||
		!strings.Contains(rootView, `\x1b]52;remote\a\x1b[2J\nvalue`) {
		t.Fatal("root evidence lost aligned labels or escaped remote text")
	}
}

func assertInspectorSafeStyles(t *testing.T, model *Model, view string) {
	t.Helper()
	if strings.Contains(view, "\x1b]52;remote") || strings.Contains(view, "\x1b[2J") ||
		strings.ContainsRune(view, '\a') {
		t.Fatal("remote inspector value became a terminal control")
	}
	if !strings.Contains(view, model.theme.Heading.Render(ui.Safe("remote\x1b]52;remote\x07\x1b[2J\nvalue"))) {
		t.Fatal("inspector lost safely styled title")
	}
	if strings.Contains(view, `\x1b[38;`) || strings.Contains(view, `\x1b[0m`) {
		t.Fatal("trusted local ANSI became visible escape text")
	}
}

func TestFileInspectorPreservesPreviewViewportAndBytes(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{40, 12}, {80, 24}, {120, 40}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			model := fileViewModel(t, ui.NewTheme(true, true))
			payload := []byte(strings.Repeat("visible preview row\n", 64))
			expected := bytes.Clone(payload)
			model.preview = testPreviewContent(t, &v1.FilesystemReadResult{
				Data: payload, RequestedLength: uint32(len(payload)), Eof: true,
			})
			model.selectionStale = true
			model.Resize(size[0], size[1])
			layout := model.dimensions()
			width, height := layout.detailWidth-paneBorderLines, layout.detailHeight-paneBorderLines
			lines := model.previewDetailLines(model.metadataLines(), width, height)
			viewport := model.previewHeight()
			preview := model.previewLines(width, viewport)
			headers := previewHeaderHeight(viewport)
			data := preview[headers:]
			if len(lines) > height || len(data) == 0 || !slices.Equal(lines[len(lines)-len(data):], data) {
				t.Fatalf("inspector hid or changed allocated preview rows: %q", lines)
			}
			view := model.selectionDetails(layout)
			if !strings.Contains(view, "visible preview row") || !strings.Contains(view, "STALE") {
				t.Fatal("compact inspector hid opened content or stale evidence")
			}
			assertInspectorPreviewSummary(t, model, view, width)
			model.scrollPreview("ctrl+pgdown")
			if model.previewLine != viewport-headers {
				t.Fatal("preview page step disagrees with visible content height")
			}
			if !bytes.Equal(payload, expected) {
				t.Fatal("inspector rendering or scrolling changed owned preview bytes")
			}
		})
	}
}

func TestFileInspectorKeepsFailuresVisibleInSmallPanes(t *testing.T) {
	t.Parallel()
	for _, state := range []struct {
		set  func(*Model)
		name string
		want string
	}{
		{
			name: "metadata-error", want: "denied",
			set: func(model *Model) { model.metadataErr = errors.New("denied") },
		},
		{
			name: "metadata-loading", want: "Inspecting…",
			set: func(model *Model) { model.metadata, model.metadataBusy = nil, true },
		},
		{
			name: "content-error", want: "denied",
			set: func(model *Model) { model.previewErr = errors.New("denied") },
		},
		{
			name: "content-disabled", want: "Read disabled",
			set: func(model *Model) { model.readBound = 0 },
		},
		{
			name: "content-unsupported", want: "Read unsupported",
			set: func(model *Model) {
				model.target.root.ContentReadAllowed = true
				model.target.root.ContentReadSupported = false
			},
		},
	} {
		t.Run(state.name, func(t *testing.T) {
			t.Parallel()
			model := fileViewModel(t, ui.NewTheme(true, true))
			state.set(model)
			for _, size := range [][2]int{{40, 12}, {80, 24}, {120, 40}} {
				model.Resize(size[0], size[1])
				if view := model.selectionDetails(model.dimensions()); !strings.Contains(view, state.want) {
					t.Fatalf("%dx%d hid %s: %q", size[0], size[1], state.name, view)
				}
			}
		})
	}
}

func TestFileInspectorExpandsOnlyTechnicalEvidence(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"unchanged", "source", "revision", "identity"} {
		t.Run(change, func(t *testing.T) {
			t.Parallel()
			model := fileViewModel(t, ui.NewTheme(true, true))
			model.preview = testPreviewContent(t, inspectorReadResult(change))
			model.Resize(120, 40)
			layout := model.dimensions()
			compact := model.selectionDetails(layout)
			model.showDetails = true
			expanded := model.selectionDetails(layout)
			assertInspectorEvidenceVisibility(t, compact, expanded)
			wantSource := "CHANGED"
			if change == "unchanged" {
				wantSource = "no change detected"
			}
			if !strings.Contains(expanded, wantSource) {
				t.Fatalf("read evidence lost %s source truth: %q", change, expanded)
			}
		})
	}
}

func assertInspectorEvidenceVisibility(t *testing.T, compact, expanded string) {
	t.Helper()
	for _, evidence := range []string{"Native ID", "Weak rev", "Root ID", "not immutable"} {
		if strings.Contains(compact, evidence) {
			t.Fatalf("compact inspector leaked expanded %s evidence", evidence)
		}
	}
	for _, evidence := range []string{
		"Read evidence", "Native evidence", "Directory evidence", "PARTIAL", "not immutable",
	} {
		if !strings.Contains(expanded, evidence) {
			t.Fatalf("expanded inspector hid %s evidence: %q", evidence, expanded)
		}
	}
}

func assertInspectorPreviewSummary(t *testing.T, model *Model, view string, width int) {
	t.Helper()
	for line := range strings.SplitSeq(view, "\n") {
		if ansi.StringWidth(line) > width {
			t.Fatal("inspector exceeded its allocated width")
		}
	}
	if model.width < splitPaneWidth {
		return
	}
	for _, label := range []string{"Kind", "Size", "Mode", "Modified"} {
		if !strings.Contains(view, label) {
			t.Fatalf("wide preview lost %s summary", label)
		}
	}
}

func inspectorReadResult(change string) *v1.FilesystemReadResult {
	before, after := testPreviewMetadata(), testPreviewMetadata()
	result := &v1.FilesystemReadResult{
		Data: []byte("ok"), RequestedLength: 8, Eof: true, Before: before, After: after,
	}
	switch change {
	case "source":
		result.SourceChanged = true
	case "revision":
		after.Revision[0] ^= 1
		result.SourceChanged = true
	case "identity":
		after.Identity = []byte("different object")
	case "unchanged":
	}
	return result
}
