package packages

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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
		{state: "half-installed", desired: "install", nativeError: "ok", class: "broken", label: "broken"},
		{state: "half-configured", desired: "install", nativeError: "ok", class: "broken", label: "broken"},
		{state: "installed", desired: "install", nativeError: "reinstreq", class: "broken", label: "broken"},
		{state: "not-installed", desired: "purge", nativeError: "ok", class: "other", label: "not fully installed"},
		{state: "unpacked", desired: "install", nativeError: "ok", class: "other", label: "not fully installed"},
		{
			state:       "triggers-awaited",
			desired:     "install",
			nativeError: "ok",
			class:       "other",
			label:       "not fully installed",
		},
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
				Provider: providerDpkg, Scope: "system", NativeId: "sample:arm64", Name: "Sample",
				Version: new("1:2.0~rc1-3"), Architecture: new("arm64"), State: test.state,
				DesiredState: test.desired, ErrorState: test.nativeError,
			}
			if stateClass(native) != test.class || !strings.Contains(stateLabel(native), test.label) {
				t.Fatalf("misleading state: class=%q label=%q", stateClass(native), stateLabel(native))
			}
			for _, query := range []string{
				"sample", "1:2.0~rc1", "arm64", providerDpkg,
				test.state, test.desired, test.nativeError, test.class,
			} {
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

func TestNonDPKGStatesKeepProviderMeaning(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"installed", "half-configured", "config-files", "staged"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			native := &v1.InstalledPackage{
				Provider: "native-provider", State: state, DesiredState: "hold", ErrorState: "not-observed",
			}
			if stateClass(native) != state || stateLabel(native) != state || tableState(native) != state {
				t.Fatal("another provider's native state inherited dpkg health or selection semantics")
			}
		})
	}
}

func TestHomebrewInventoryKeepsInstalledVersionsAndPackageKinds(t *testing.T) {
	t.Parallel()
	model := New(nil)
	model.active = true
	model.inventory = inventory{
		source: "darwin:homebrew-installed-metadata", received: true, complete: true, coverageKnown: true,
	}
	for _, identity := range []struct {
		id      string
		kind    string
		version string
	}{
		{id: "opaque:keg-one", kind: "formula", version: "1.2.3_1"},
		{id: "opaque:keg-two", kind: "formula", version: "2.0-beta,4"},
		{id: "opaque:app-three", kind: "cask", version: "2026.11,12345"},
	} {
		native := &v1.InstalledPackage{
			Provider: "homebrew", Scope: "prefix:/opt/homebrew", NativeId: identity.id,
			Name: "sample", NativeKind: identity.kind, Version: new(identity.version), State: "installed",
		}
		model.inventory.entries = append(model.inventory.entries, packageEntry{
			native: native, key: qualifiedKey(native.GetProvider(), native.GetScope(), native.GetNativeId()),
		})
		model.inventory.count(native)
	}
	model.filter()
	model.Resize(120, 37)
	if model.rows.Len() != 3 || model.rows.Key(0) == model.rows.Key(1) || model.rows.Key(1) == model.rows.Key(2) {
		t.Fatal("formula versions or cask identity collapsed into a display name")
	}
	summary := model.summary()
	if !strings.Contains(summary, "3 installed") || strings.Contains(summary, "broken") ||
		strings.Contains(summary, "other") {
		t.Fatalf("installed Homebrew metadata received dpkg health counts: %q", summary)
	}
	cells := make([]string, 4)
	model.rows.Cells(1, cells)
	if cells[1] != "2.0-beta,4" || cells[2] != "unknown" || cells[3] != "installed" {
		t.Fatalf("native version or absent architecture changed: %v", cells)
	}
	for index, kind := range []string{"formula", "formula", "cask"} {
		model.table.SetIndex(index, &model.rows)
		lines := model.detailLines()
		assertPackagePresentationFields(t, lines, map[string]string{"Kind": kind})
		assertPackagePresentationAbsent(t, lines, "Wanted", "Error", "Scope", "Native ID")
		assertPackagePresentationFields(t, model.diagnosticsLines(), map[string]string{
			"Scope": model.rows.entries[index].native.GetScope(),
		})
		if !matches(model.rows.entries[index].native, kind) {
			t.Fatalf("native kind %q did not match the loaded filter", kind)
		}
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
	if result.entries[1].native.GetVersion() != "2:3.0~rc1-9" ||
		result.entries[1].recordID != second.GetRecords()[0].GetId() {
		t.Fatal("raw native version or inspection record ID was lost")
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
	if err != nil || result.complete || !result.partial || result.providerLabel() != unknownValue {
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
	lines := model.detailLines()
	assertPackagePresentationSafe(t, lines, entry.native.GetName(), "second\x1b[31m\u202e")
	assertPackagePresentationFields(t, lines, map[string]string{"Version": "not observed"})
}

func TestInventoryLayoutFitsAndKeepsSelectionVisible(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 21}, {120, 37}, {48, 12}, {12, 4}, {1, 1}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			model := New(nil)
			model.active = true
			model.inventory = inventory{
				source: "dpkg:system-status-file", received: true,
				complete: true, coverageKnown: true,
			}
			for index := range 100 {
				model.inventory.entries = append(model.inventory.entries,
					testPackage(fmt.Sprintf("pkg-%03d", index), "system", "arm64"))
			}
			model.filter()
			model.Resize(size[0], size[1])
			model.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
			if model.table.Index() != 99 {
				t.Fatal("end failed to select last inventory record")
			}
			check := func() {
				t.Helper()
				content := model.View().Content
				if lipgloss.Width(content) != size[0] || lipgloss.Height(content) != size[1] {
					t.Fatalf("allocation %dx%d produced %dx%d", size[0], size[1],
						lipgloss.Width(content), lipgloss.Height(content))
				}
			}
			check()
			if size[0] >= 80 && !strings.Contains(model.View().Content, "pkg-099") {
				t.Fatal("last selected record scrolled outside visible rows")
			}
			model.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
			check()
			model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
			model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			check()
			model.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
			check()
			model.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
			check()
			model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
			check()
		})
	}
}

func TestInventoryUncertaintyRemainsAvailableWithoutRows(t *testing.T) {
	t.Parallel()
	model := New(nil)
	model.active = true
	model.Resize(80, 21)
	model.inventory = inventory{
		received: true, partial: true,
		limitations: []string{"native provider unsupported"},
	}
	model.err = "permission denied"
	model.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	if model.CapturesInput() {
		t.Fatal("read-only inventory diagnostics trapped global navigation")
	}
	lines := model.currentDetailLines()
	assertPackagePresentationFields(t, lines, map[string]string{
		"Provider": unknownValue, "Error": model.err, "Limit": model.inventory.limitations[0],
	})
	if !strings.Contains(packagePresentationValue(t, lines, "Coverage"), unknownValue) {
		t.Fatal("unknown inventory coverage became known")
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.CapturesInput() {
		t.Fatal("closing details retained local input capture")
	}
}

func TestSelectedFactsKeepDiagnosticsExplicit(t *testing.T) {
	t.Parallel()
	model := New(nil)
	model.active = true
	model.Resize(120, 37)
	entry := testPackage("sample", "system", "arm64")
	entry.native.Version = new("1.0")
	entry.native.ProviderRevision = []byte("revision")
	model.inventory.entries = []packageEntry{entry}
	model.inventory.limitations = []string{"native visibility incomplete"}
	model.filter()
	facts := model.View().Content
	revision := hex.EncodeToString(entry.native.GetProviderRevision())
	for _, hidden := range []string{
		entry.native.GetProvider(), entry.native.GetScope(), entry.native.GetNativeId(),
		revision, model.inventory.limitations[0],
	} {
		if strings.Contains(facts, hidden) {
			t.Fatalf("default selected facts exposed diagnostic or redundant field %q", hidden)
		}
	}
	entry.native.DesiredState = "hold"
	entry.native.ErrorState = "reinstreq"
	facts = model.View().Content
	if !strings.Contains(facts, entry.native.GetDesiredState()) ||
		!strings.Contains(facts, entry.native.GetErrorState()) {
		t.Fatal("selected facts hid relevant native states")
	}
	model.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	if !model.diagnostics || model.CapturesInput() {
		t.Fatal("diagnostics key did not open a passive explicit view")
	}
	diagnostics := model.View().Content
	if !strings.Contains(diagnostics, entry.native.GetNativeId()) ||
		!strings.Contains(diagnostics, revision) || !strings.Contains(diagnostics, model.inventory.limitations[0]) {
		t.Fatal("explicit diagnostics lost identity or native limitations")
	}
	model.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	if model.diagnostics || model.CapturesInput() {
		t.Fatal("diagnostics key did not restore inventory navigation")
	}
}

func testPackage(name, scope, architecture string) packageEntry {
	native := &v1.InstalledPackage{
		Provider: providerDpkg, Scope: scope, NativeId: name + ":" + architecture, Name: name,
		NativeKind: "deb", Architecture: new(architecture), State: "installed",
		DesiredState: "install", ErrorState: "ok",
	}
	key := qualifiedKey(native.GetProvider(), native.GetScope(), native.GetNativeId())
	return packageEntry{key: key, recordID: "record:" + key, native: native}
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
