package files

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestNativeComponentsNeverRoundTripThroughDisplayOrLocalPaths(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		display  string
		native   []byte
		encoding v1.FilesystemNameEncoding
	}{
		{
			name:     "POSIX-invalid-UTF8-and-control",
			encoding: v1.FilesystemNameEncoding_FILESYSTEM_NAME_ENCODING_POSIX_BYTES,
			native:   []byte{0xff, '\x1b', 'x'}, display: `\xff\x1bx`,
		},
		{
			name:     "Windows-unpaired-UTF16",
			encoding: v1.FilesystemNameEncoding_FILESYSTEM_NAME_ENCODING_WINDOWS_UTF16LE,
			native:   []byte{0x00, 0xd8, 'x', 0x00}, display: `\ud800x`,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			root := testRoot()
			root.NameEncoding = test.encoding
			parentNative := "held-parent"
			if test.encoding == v1.FilesystemNameEncoding_FILESYSTEM_NAME_ENCODING_WINDOWS_UTF16LE {
				parentNative = string([]byte{'p', 0})
			}
			parent := location{root: root, components: []component{{native: parentNative, display: "parent"}}}
			row := fileRow{native: string(test.native), display: test.display}
			child, valid := parent.child(&row)
			if !valid {
				t.Fatal("native name unexpectedly exceeded consumer bounds")
			}
			request := child.wire()
			if request.GetPath().GetEncoding() != test.encoding ||
				!bytes.Equal(request.GetPath().GetComponents()[1], test.native) {
				t.Fatalf("native name was reconstructed from display text: %v", request.GetPath())
			}
			child.components[0].native = "mutated-child"
			request.Path.Components[1][0] ^= 0xff
			if parent.components[0].native != parentNative || child.components[1].native != string(test.native) {
				t.Fatal("mutable request or child changed retained native history")
			}
		})
	}
}

func TestSelectionUsesNativeNamesDespiteDisplayCollisionAndRepeatedObservation(t *testing.T) {
	t.Parallel()
	entries := []*v1.FilesystemEntry{
		{Name: []byte{0xff}, DisplayName: `\xff`, AccessibleName: true},
		{Name: []byte(`\xff`), DisplayName: `\xff`, AccessibleName: true},
		{Name: []byte{0xff}, DisplayName: `\xff`, AccessibleName: true},
	}
	model := New(ui.NewTheme(true, true))
	model.picker = false
	model.table = fileTable()
	model.Resize(80, 24)
	if !model.rows.add(entries, 1, 20, "") {
		t.Fatal("small native page was rejected")
	}
	model.table.Sync(&model.rows)
	model.restore = anchor{native: string(entries[1].GetName()), ordinal: 99}
	model.restoreSelection()
	if model.table.Index() != 1 {
		t.Fatal("history restored a display-equal but native-different filename")
	}
	if model.rows.Key(0) == model.rows.Key(1) || model.rows.Key(0) == model.rows.Key(2) {
		t.Fatal("native name collisions or repeated enumeration observations share table identity")
	}
	model.rows.filter("unvisited-name")
	if model.rows.Len() != 0 || model.rows.loaded != 3 {
		t.Fatal("loaded-row filter discarded native observations or invented an unvisited match")
	}
	model.rows.filter("")
	if model.rows.at(0).native != string([]byte{0xff}) || model.rows.at(2).ordinal != 22 {
		t.Fatal("filtering changed raw native names or enumeration order")
	}
}

func TestNativeWindowEvictsWithoutSortingOrRetainingOldRows(t *testing.T) {
	t.Parallel()
	var rows directoryRows
	for page := range retainedPages + 1 {
		entries := make([]*v1.FilesystemEntry, pageEntries)
		for index := range entries {
			// Descending display names make an accidental global sort observable.
			native := fmt.Sprintf("%03d-%03d", page, pageEntries-index)
			entries[index] = &v1.FilesystemEntry{Name: []byte(native), DisplayName: native, AccessibleName: true}
		}
		if !rows.add(entries, uint64(page+1), uint64(page*pageEntries), "") {
			t.Fatal("bounded native page was rejected")
		}
		if len(rows.pages) > retainedPages || rows.loaded > retainedRows || rows.bytes > retainedBytes {
			t.Fatalf("retention escaped bounds: pages=%d rows=%d bytes=%d", len(rows.pages), rows.loaded, rows.bytes)
		}
	}
	if !rows.evicted || rows.pages[0].number != 2 || rows.at(0).ordinal != pageEntries ||
		rows.at(0).native != "001-128" || rows.at(rows.Len()-1).native != "004-001" {
		t.Fatal("eviction rewound or sorted the native enumeration window")
	}
	rows.filter("000-")
	if rows.Len() != 0 || rows.loaded != retainedRows {
		t.Fatal("loaded-row filter reopened an evicted page")
	}
}

func TestEmptyEOFDoesNotEvictRetainedDirectoryNames(t *testing.T) {
	t.Parallel()
	var rows directoryRows
	for page := range retainedPages {
		entries := make([]*v1.FilesystemEntry, pageEntries)
		for index := range entries {
			name := fmt.Sprintf("entry-%03d", page*pageEntries+index)
			entries[index] = &v1.FilesystemEntry{Name: []byte(name), DisplayName: name, AccessibleName: true}
		}
		if !rows.add(entries, uint64(page+1), uint64(page*pageEntries), "") {
			t.Fatal("valid bounded directory entries were rejected")
		}
	}
	first, last, retainedSize := rows.Key(0), rows.Key(rows.Len()-1), rows.bytes
	if !rows.add(nil, retainedPages+1, retainedRows, "") {
		t.Fatal("empty final native page was rejected")
	}
	if rows.Len() != retainedRows || rows.Key(0) != first || rows.Key(rows.Len()-1) != last || rows.evicted {
		t.Fatal("empty EOF discarded names or changed native window order")
	}
	if rows.bytes != retainedSize || len(rows.pages) != retainedPages {
		t.Fatal("empty EOF consumed retention without any directory data")
	}
}

func TestHistoryBoundsAndForwardBranchUseNativeTargets(t *testing.T) {
	t.Parallel()
	model := New(ui.NewTheme(true, true))
	model.active = true
	model.sessionCtx = t.Context()
	model.api = &directoryScript{
		list: func(context.Context, *v1.FilesystemListRequest) (*v1.FilesystemListResult, error) {
			t.Error("history navigation issued a list before its command ran")
			return nil, context.Canceled
		},
		close: func(context.Context, *v1.FilesystemCloseRequest) error {
			t.Error("unopened history directory created a cursor to close")
			return nil
		},
	}
	root := testRoot()
	for index := range historyTargets + 6 {
		target := location{
			root:       root,
			components: []component{{native: fmt.Sprintf("native-%d", index), display: "same"}},
		}
		// Navigation state changes synchronously. Its broker commands are not run
		// here; cursor lifetime has separate asynchronous regression coverage.
		model.navigate(target, anchor{native: "selected-native"}, "history test")
	}
	if len(model.history) != historyTargets || model.historyIndex != historyTargets-1 ||
		model.history[0].target.components[0].native != "native-6" {
		t.Fatal("history did not evict exactly the oldest native targets")
	}
	model.historyIndex = 10
	current := model.history[10].target.clone()
	model.target = &current
	branch := location{root: root, components: []component{{native: string([]byte{0xff}), display: "same"}}}
	model.navigate(branch, anchor{native: "branch-selection"}, "new branch")
	if len(model.history) != 12 || model.historyIndex != 11 ||
		model.history[11].selection.native != "branch-selection" {
		t.Fatal("new native branch preserved forward history or lost its selection anchor")
	}
	model.target.components[0].native = "changed-current"
	if model.history[11].target.components[0].native != string([]byte{0xff}) {
		t.Fatal("current native breadcrumb aliased a history target's component slice")
	}
	if cleanup := model.Close(); cleanup != nil {
		cleanup()
	}
}

func TestPermissionSpecialBitsAndAbsentWindowsACLsRemainHonest(t *testing.T) {
	t.Parallel()
	mode := uint32(0o7754)
	got := permissions(&v1.FilesystemMetadata{UnixMode: &mode})
	if got != "rwsr-sr-T (7754)" {
		t.Fatalf("special permissions = %q", got)
	}
	if got = permissions(&v1.FilesystemMetadata{}); !strings.Contains(got, "unavailable") ||
		!strings.Contains(got, "no ACL inference") {
		t.Fatalf("missing native permissions became fabricated ACLs: %q", got)
	}
}
