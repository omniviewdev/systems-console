package packages

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

func TestNativeStatesAndLoadedFactSearch(t *testing.T) {
	t.Parallel()
	cases := []struct {
		state       string
		desired     string
		nativeError string
		class       string
		label       string
	}{
		{state: "installed", desired: "install", nativeError: "ok", class: "installed", label: "installed"},
		{state: "installed", desired: "hold", nativeError: "ok", class: "installed", label: "installed (held)"},
		{
			state:       "config-files",
			desired:     "deinstall",
			nativeError: "ok",
			class:       "residual",
			label:       "residual config files",
		},
		{state: "half-configured", desired: "install", nativeError: "ok", class: "broken", label: "broken"},
		{state: "installed", desired: "install", nativeError: "reinstreq", class: "broken", label: "broken"},
		{state: "unpacked", desired: "install", nativeError: "ok", class: "other", label: "not fully installed"},
		{
			state:       "triggers-pending",
			desired:     "install",
			nativeError: "ok",
			class:       "other",
			label:       "not fully installed",
		},
	}
	for _, test := range cases {
		t.Run(test.state+"/"+test.desired+"/"+test.nativeError, func(t *testing.T) {
			t.Parallel()
			native := &v1.InstalledPackage{
				Provider: "dpkg", Scope: "system", NativeId: "sample:arm64", Name: "Sample",
				Version: new("1:2.0~rc1-3"), Architecture: new("arm64"), State: test.state,
				DesiredState: test.desired, ErrorState: test.nativeError,
			}
			if stateClass(native) != test.class || !strings.Contains(stateLabel(native), test.label) {
				t.Fatalf("misleading state: class=%q label=%q", stateClass(native), stateLabel(native))
			}
			for _, query := range []string{"sample", "1:2.0~rc1", "arm64", "dpkg", test.state, test.desired, test.nativeError, test.class} {
				if !matches(native, query) {
					t.Errorf("loaded fact %q did not match", query)
				}
			}
			if matches(native, "not-present-in-loaded-facts") {
				t.Error("search invented a match")
			}
		})
	}
}

func TestQualifiedSelectionSurvivesRefreshAndFilter(t *testing.T) {
	t.Parallel()
	model := New(nil)
	model.Resize(80, 24)
	first := testPackage("same", "system", "amd64")
	second := testPackage("same", "system", "arm64")
	third := testPackage("same", "offline:other", "arm64")
	model.inventory.entries = []packageEntry{first, second, third}
	model.filter()
	model.table.SetIndex(1, &model.rows)
	selected := model.table.Selected()
	model.inventory.entries = []packageEntry{third, first, second}
	model.filter()
	if model.table.Selected() != selected || model.table.Index() != 2 {
		t.Fatal("refresh moved selection to a different qualified native package")
	}
	model.query = "arm64"
	model.filter()
	if model.rows.Len() != 2 || model.table.Selected() != selected {
		t.Fatal("filter lost selected architecture or conflated scopes")
	}
	if qualifiedKey("a", "bc", "d") == qualifiedKey("ab", "c", "d") {
		t.Fatal("qualified keys collide across provider and scope boundaries")
	}
}

func TestStaleResultsCannotReplaceNewView(t *testing.T) {
	t.Parallel()
	model := New(nil)
	model.active, model.sessionEpoch, model.viewEpoch = true, 10, 3
	model.loading = true
	stale := inventoryMsg{
		sessionEpoch: 10,
		viewEpoch:    2,
		result:       inventory{entries: []packageEntry{testPackage("old", "system", "arm64")}},
	}
	model.Update(stale)
	if len(model.inventory.entries) != 0 || !model.loading {
		t.Fatal("previous request replaced current facts or loading state")
	}
	stale.sessionEpoch, stale.viewEpoch = 9, 3
	model.Update(stale)
	if len(model.inventory.entries) != 0 {
		t.Fatal("previous host replaced current facts")
	}
	canceled := false
	model.cancel = func() { canceled = true }
	model.Close()
	if !canceled {
		t.Fatal("Close did not cancel active request immediately")
	}
	stale.sessionEpoch, stale.viewEpoch = 10, model.viewEpoch
	model.Update(stale)
	if len(model.inventory.entries) != 0 {
		t.Fatal("closed pane accepted late facts")
	}
}

func TestSearchCancelRestoresLoadedFilterAndBlocksCommands(t *testing.T) {
	t.Parallel()
	model := New(nil)
	model.active = true
	model.inventory.entries = []packageEntry{
		testPackage("alpha", "system", "arm64"),
		testPackage("beta", "system", "amd64"),
	}
	model.query = "alpha"
	model.filter()
	model.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	model.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	if !model.CapturesInput() || model.query != "alphar" || model.loading {
		t.Fatal("search key escaped to refresh or root navigation")
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.CapturesInput() || model.query != "alpha" || model.rows.Len() != 1 {
		t.Fatal("cancel failed to restore pre-search loaded facts")
	}
}

func TestPackagePagingKeepsNativeVersionsAndCoverage(t *testing.T) {
	t.Parallel()
	first := testPage("one", "rev")
	first.NextCursor = "next"
	second := testPage("two", "rev")
	second.Records[0].GetInstalledPackage().Version = new("2:3.0~rc1-9")
	reader := &scriptedInventory{pages: []*v1.Batch{first, second}}
	result, err := readInventory(t.Context(), reader)
	if err != nil || len(result.entries) != 2 || !result.complete || result.partial {
		t.Fatalf(
			"paged native inventory failed: count=%d complete=%v partial=%v err=%v",
			len(result.entries),
			result.complete,
			result.partial,
			err,
		)
	}
	if reader.calls != 1 || reader.request.GetProbe() != "packages" ||
		reader.request.GetOperation() != v1.Operation_LIST ||
		reader.request.GetCursor() != "next" ||
		len(reader.request.GetFields()) != 0 {
		t.Fatal("continuation changed selectors or requested enrichment")
	}
	if result.entries[1].native.GetVersion() != "2:3.0~rc1-9" {
		t.Fatal("raw native epoch/version was normalized")
	}
}

func TestChangingProviderRevisionAndFailedContinuationStayPartial(t *testing.T) {
	t.Parallel()
	for _, changedRevision := range []bool{false, true} {
		t.Run(
			map[bool]string{false: "continuation error", true: "revision change"}[changedRevision],
			func(t *testing.T) {
				t.Parallel()
				first := testPage("one", "before")
				first.NextCursor = "next"
				reader := &scriptedInventory{pages: []*v1.Batch{first, testPage("two", "after")}}
				if !changedRevision {
					reader.err = errors.New("connection lost")
				}
				result, err := readInventory(t.Context(), reader)
				if err != nil || len(result.entries) != 1 || result.complete || !result.partial ||
					len(result.limitations) == 0 {
					t.Fatalf(
						"partial facts lost or shown complete: count=%d complete=%v partial=%v err=%v",
						len(result.entries),
						result.complete,
						result.partial,
						err,
					)
				}
			},
		)
	}
}

func TestMissingProviderNeverAppearsHealthyEmpty(t *testing.T) {
	t.Parallel()
	reader := &scriptedInventory{pages: []*v1.Batch{{}}}
	result, err := readInventory(t.Context(), reader)
	if err != nil || result.complete || !result.partial || !strings.Contains(result.providerLine(), "unknown") {
		t.Fatalf("missing provider looked healthy: complete=%v partial=%v err=%v", result.complete, result.partial, err)
	}
	if result.coverageKnown {
		t.Fatal("absent enumeration completeness became known")
	}
}

func TestDetailsEscapeRemoteControlsAndPreserveOptionalAbsence(t *testing.T) {
	t.Parallel()
	model := New(nil)
	entry := testPackage("unsafe\x1b]52;c;secret\a", "system", "arm64")
	entry.native.Description = new("first\nsecond\x1b[31m\u202e")
	entry.native.Version = nil
	model.inventory.entries = []packageEntry{entry}
	model.filter()
	details := strings.Join(model.detailLines(), "\n")
	if strings.ContainsAny(details, "\x1b\a\u202e") || !strings.Contains(details, "Version: not observed") {
		t.Fatal("remote controls reached details or absent version became an empty value")
	}
}

func testPackage(name, scope, architecture string) packageEntry {
	native := &v1.InstalledPackage{
		Provider: "dpkg", Scope: scope, NativeId: name + ":" + architecture, Name: name,
		Architecture: new(architecture), State: "installed", DesiredState: "install", ErrorState: "ok",
	}
	return packageEntry{
		key:    qualifiedKey(native.GetProvider(), native.GetScope(), native.GetNativeId()),
		native: native,
	}
}

func testPage(name, revision string) *v1.Batch {
	entry := testPackage(name, "system", "arm64")
	entry.native.ProviderRevision = []byte(revision)
	return &v1.Batch{
		Metadata: &v1.Metadata{Source: "dpkg:system-status-file", EnumerationComplete: new(true)},
		Records:  []*v1.Record{{Id: entry.key, Value: &v1.Record_InstalledPackage{InstalledPackage: entry.native}}},
	}
}

type scriptedInventory struct {
	err     error
	request *v1.Request
	pages   []*v1.Batch
	calls   int
}

func (reader *scriptedInventory) Packages(context.Context) (*v1.Batch, error) {
	return reader.pages[0], nil
}

func (reader *scriptedInventory) Call(_ context.Context, request *v1.Request) (*v1.Batch, error) {
	reader.calls++
	reader.request = request
	if reader.err != nil {
		return nil, reader.err
	}
	return reader.pages[reader.calls], nil
}
