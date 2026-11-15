package packages

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

func TestSelectedMetadataRequestsOnlyExplicitRecord(t *testing.T) {
	t.Parallel()
	first, second := testPage("first", "revision"), testPage("second", "revision")
	first.Records = append(first.Records, second.GetRecords()...)
	first.Records[1].Id = "opaque-record-id"
	loaded, err := readInventory(t.Context(), &scriptedInventory{pages: []*v1.Batch{first}})
	if err != nil {
		t.Fatal(err)
	}
	model := inspectionModel(loaded.entries...)
	model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	selected := model.table.Selected()
	api := &selectedPackageAPI{fetch: func(_ context.Context, recordID string) (*v1.Batch, error) {
		if recordID != "opaque-record-id" {
			t.Fatalf("inspection used display/native identity instead of wire record ID: %q", recordID)
		}
		return inspectionBatch(loaded.entries[1], &v1.PackageMetadata{Homepage: new("https://selected.example")}), nil
	}}
	if strings.Contains(model.View().Content, "https://selected.example") {
		t.Fatal("inventory invented unloaded enrichment")
	}
	openInspection(t, model, api)
	if api.calls != 1 || model.table.Selected() != selected ||
		!strings.Contains(model.View().Content, "Homepage: https://selected.example") {
		t.Fatal("explicit inspection lost selection or selected metadata")
	}
	if model.inspectPackage(t.Context(), api) != nil || api.calls != 1 {
		t.Fatal("opening unchanged selected evidence repeated its read")
	}
	for _, entry := range model.inventory.entries {
		if entry.native.GetMetadata() != nil || entry.native.Description != nil {
			t.Fatal("selected enrichment was copied into inventory rows")
		}
	}
}

func TestSelectedMetadataVisibleValuesAndProvenance(t *testing.T) {
	t.Parallel()
	brew := testPackage("sample-app", "prefix:/opt/homebrew", "arm64")
	brew.native.Provider, brew.native.NativeKind = "homebrew", "cask"
	brew.native.Version = new("2026.11,123")
	brew.key = qualifiedKey(brew.native.GetProvider(), brew.native.GetScope(), brew.native.GetNativeId())
	for _, test := range []struct {
		name     string
		entry    packageEntry
		metadata *v1.PackageMetadata
		want     []string
	}{
		{
			name: "dpkg", entry: testPackage("sample", "system", "arm64"),
			metadata: &v1.PackageMetadata{
				Homepage: new("https://example.org/sample"), SourceName: new("sample-source"),
				SourceVersion: new("2:1.0-4"), Maintainer: new("Example Team <team@example.org>"),
				Section: new("admin"), InstalledSizeBytes: new(uint64(2048)),
			},
			want: []string{
				"Kind: deb", "Metadata: dpkg status fields", "Homepage: https://example.org/sample",
				"Source: sample-source", "Source version: 2:1.0-4", "Maintainer: Example Team <team@example.org>",
				"Section: admin", "Size estimate: 2.0 KiB", "dpkg Installed-Size; not disk usage",
			},
		},
		{
			name: "homebrew", entry: brew,
			metadata: &v1.PackageMetadata{
				Homepage: new("https://example.org/app"), InstalledOnRequest: new(false),
				InstalledAsDependency: new(true), InstalledAtUnixSeconds: new(int64(1700000000)),
				SourceTap: new("vendor/apps"), PackageManagerVersion: new("4.5.6"),
			},
			want: []string{
				"Kind: cask", "Version: 2026.11,123", "Metadata: installed Homebrew files",
				"Homepage: https://example.org/app", "On request: no", "As dependency: yes",
				"Installed: 2023-11-14T22:13:20Z", "Tap: vendor/apps", "Recorded Homebrew: 4.5.6",
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model := inspectionModel(test.entry)
			api := &selectedPackageAPI{fetch: func(context.Context, string) (*v1.Batch, error) {
				batch := inspectionBatch(test.entry, test.metadata)
				batch.Records[0].GetInstalledPackage().Description = new("Installed package description")
				return batch, nil
			}}
			openInspection(t, model, api)
			visible := model.View().Content
			for _, value := range append(test.want, "Installed package description") {
				if !strings.Contains(visible, value) {
					t.Errorf("inspector lost visible value %q: %s", value, visible)
				}
			}
		})
	}
}

func TestSelectedMetadataPreservesAbsentEmptyFalseAndZero(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		metadata *v1.PackageMetadata
		want     []string
		absent   []string
	}{
		{
			name: "absent", want: []string{"Metadata: not observed"},
			absent: []string{"Homepage:", "Size estimate:", "On request:", "As dependency:", "Installed:"},
		},
		{
			name: "empty object", metadata: &v1.PackageMetadata{},
			want:   []string{"Optional fields: not observed"},
			absent: []string{"Homepage:", "Size estimate:", "On request:", "As dependency:", "Installed:"},
		},
		{
			name: "recorded empty and zero", metadata: &v1.PackageMetadata{
				Homepage: new(""), SourceName: new("source-only"), InstalledSizeBytes: new(uint64(0)),
				InstalledOnRequest: new(false), InstalledAsDependency: new(false), InstalledAtUnixSeconds: new(int64(0)),
			},
			want: []string{
				"Homepage: (empty)", "Source: source-only", "Size estimate: 0 B", "On request: no",
				"As dependency: no", "Installed: 1970-01-01T00:00:00Z",
			},
			absent: []string{"Source version:", "Optional fields: not observed"},
		},
		{
			name: "wide timestamp", metadata: &v1.PackageMetadata{InstalledAtUnixSeconds: new(int64(math.MaxInt64))},
			want: []string{"Installed: 9223372036854775807 Unix seconds"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			entry := testPackage("sample", "system", "arm64")
			model := inspectionModel(entry)
			api := &selectedPackageAPI{fetch: func(context.Context, string) (*v1.Batch, error) {
				return inspectionBatch(entry, test.metadata), nil
			}}
			openInspection(t, model, api)
			visible := model.View().Content
			for _, value := range test.want {
				if !strings.Contains(visible, value) {
					t.Errorf("recorded optional value %q missing", value)
				}
			}
			for _, value := range test.absent {
				if strings.Contains(visible, value) {
					t.Errorf("unobserved optional value %q invented", value)
				}
			}
		})
	}
}

func TestNativeKindNeverComesFromOpaqueIdentity(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"", "future-native-kind"} {
		t.Run(fmt.Sprintf("kind=%q", kind), func(t *testing.T) {
			t.Parallel()
			entry := testPackage("sample", "prefix:/opt/homebrew", "arm64")
			entry.native.Provider, entry.native.NativeId, entry.native.NativeKind = "homebrew", "formula/misleading", kind
			model := inspectionModel(entry)
			model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			visible := model.View().Content
			if strings.Contains(visible, "Kind: formula") || strings.Contains(visible, "Kind: cask") {
				t.Fatal("inspector inferred native kind from opaque ID")
			}
			if kind != "" && !strings.Contains(visible, "Kind: "+kind) {
				t.Fatal("inspector discarded unknown backend native kind")
			}
		})
	}
}

func TestLateInspectionCannotReplaceCurrentSelection(t *testing.T) {
	t.Parallel()
	first, second := testPackage("first", "system", "arm64"), testPackage("second", "system", "arm64")
	model := inspectionModel(first, second)
	model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	api := &selectedPackageAPI{fetch: func(_ context.Context, recordID string) (*v1.Batch, error) {
		entry := first
		if recordID == second.recordID {
			entry = second
		}
		return inspectionBatch(
			entry,
			&v1.PackageMetadata{Homepage: new("https://" + entry.native.GetName() + ".example")},
		), nil
	}}
	oldCommand := model.inspectPackage(t.Context(), api)
	if oldCommand == nil {
		t.Fatal("first selected inspection did not start")
	}
	oldResult := oldCommand()
	model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	currentCommand := model.inspectPackage(t.Context(), api)
	if currentCommand == nil {
		t.Fatal("second selected inspection did not start")
	}
	model.Update(oldResult)
	if !strings.Contains(model.View().Content, "Reading selected metadata") ||
		strings.Contains(model.View().Content, "https://first.example") {
		t.Fatal("late first result replaced pending second selection")
	}
	model.Update(currentCommand())
	model.Update(oldResult)
	if !strings.Contains(model.View().Content, "https://second.example") || model.table.Selected() != second.key {
		t.Fatal("late first result replaced completed second selection")
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	model.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	currentCommand = model.inspectPackage(t.Context(), api)
	if currentCommand == nil {
		t.Fatal("returned selection did not start a fresh inspection")
	}
	model.Update(oldResult)
	if !strings.Contains(model.View().Content, "Reading selected metadata") ||
		strings.Contains(model.View().Content, "https://first.example") {
		t.Fatal("late prior generation replaced the same selected identity")
	}
	model.Update(currentCommand())
	if !strings.Contains(model.View().Content, "https://first.example") {
		t.Fatal("fresh result for returned selection was lost")
	}
}

func TestInspectionCancelsBeforeLateNativeReadReturns(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		cancel func(*Model)
		name   string
	}{
		{name: "selection", cancel: func(model *Model) { model.Update(tea.KeyPressMsg{Code: tea.KeyDown}) }},
		{name: "filter", cancel: func(model *Model) {
			model.query = "second"
			model.filter()
		}},
		{name: "details close", cancel: func(model *Model) {
			model.details = true
			model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		}},
		{name: "pane close", cancel: func(model *Model) { model.Close() }},
		{name: "provider view", cancel: func(model *Model) { model.Update(packageKey('v')) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			first := testPackage("first", "system", "arm64")
			model := inspectionModel(first, testPackage("second", "system", "arm64"))
			api := &selectedPackageAPI{fetch: func(ctx context.Context, _ string) (*v1.Batch, error) {
				test.cancel(model)
				if !errors.Is(ctx.Err(), context.Canceled) {
					t.Fatal("view transition did not cancel its selected read synchronously")
				}
				return inspectionBatch(first, &v1.PackageMetadata{Homepage: new("https://late.example")}), nil
			}}
			command := model.inspectPackage(t.Context(), api)
			if command == nil {
				t.Fatal("selected inspection did not start")
			}
			model.Update(command())
			if strings.Contains(model.View().Content, "https://late.example") {
				t.Fatal("canceled native read reached the current inspector")
			}
		})
	}
}

func TestInspectionRejectsChangedSelectedIdentity(t *testing.T) {
	t.Parallel()
	for _, changeRecordID := range []bool{false, true} {
		t.Run(fmt.Sprintf("record ID=%v", changeRecordID), func(t *testing.T) {
			t.Parallel()
			entry := testPackage("selected", "system", "arm64")
			model := inspectionModel(entry)
			api := &selectedPackageAPI{fetch: func(context.Context, string) (*v1.Batch, error) {
				batch := inspectionBatch(entry, &v1.PackageMetadata{Homepage: new("https://wrong.example")})
				if changeRecordID {
					batch.Records[0].Id = "another-wire-record"
				} else {
					batch.Records[0].GetInstalledPackage().NativeId = "another-native-package"
				}
				return batch, nil
			}}
			openInspection(t, model, api)
			visible := model.View().Content
			if !strings.Contains(visible, "selected package identity changed") ||
				strings.Contains(visible, "https://wrong.example") || model.table.Selected() != entry.key {
				t.Fatal("inspection changed selected identity or hid identity mismatch")
			}
		})
	}
}

func TestInspectionFailureAndPartialEvidenceStayVisible(t *testing.T) {
	t.Parallel()
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprintf("partial=%v", partial), func(t *testing.T) {
			t.Parallel()
			testInspectionStatus(t, partial)
		})
	}
}

func testInspectionStatus(t *testing.T, partial bool) {
	t.Helper()
	entry := testPackage("selected", "system", "arm64")
	model := inspectionModel(entry)
	api := &selectedPackageAPI{fetch: func(context.Context, string) (*v1.Batch, error) {
		if !partial {
			return nil, errors.New("broker rejected metadata selectors")
		}
		batch := inspectionBatch(entry, &v1.PackageMetadata{})
		batch.Metadata = &v1.Metadata{
			Partial: true, Limitations: []string{"Malformed receipt time was not emitted"},
		}
		return batch, nil
	}}
	openInspection(t, model, api)
	visible := model.View().Content
	if partial {
		if !strings.Contains(strings.ToLower(visible), "partial") {
			t.Fatal("partial selected evidence looked complete")
		}
		model.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
		if !strings.Contains(model.View().Content, "Malformed receipt time was not emitted") {
			t.Fatal("selected evidence limitation disappeared from diagnostics")
		}
	} else if !strings.Contains(visible, "broker rejected metadata selectors") {
		t.Fatal("selected inspection error disappeared")
	}
	if api.calls != 1 || len(model.inventory.entries) != 1 || model.err != "" {
		t.Fatal("inspection retried, replaced inventory, or changed inventory availability")
	}
}

func TestSelectedMetadataEscapesRemoteControls(t *testing.T) {
	t.Parallel()
	entry := testPackage("selected", "system", "arm64")
	model := inspectionModel(entry)
	api := &selectedPackageAPI{fetch: func(context.Context, string) (*v1.Batch, error) {
		batch := inspectionBatch(entry, &v1.PackageMetadata{
			Homepage:   new("https://example.org/\x1b]52;c;secret\a"),
			Maintainer: new("team\u202e\nremote"), SourceTap: new("tap\x1b[31m"),
		})
		batch.Metadata = &v1.Metadata{Limitations: []string{"unsafe\x1b]52;c;secret\a"}}
		return batch, nil
	}}
	openInspection(t, model, api)
	for _, lines := range [][]string{model.detailLines(), model.diagnosticsLines()} {
		text := strings.Join(lines, "\n")
		if strings.ContainsAny(text, "\x1b\a\u202e") || !strings.Contains(text, "\\x1b") {
			t.Fatal("native metadata controls were not visibly escaped")
		}
	}
}

func TestSelectedMetadataWrapsWithinSmallInspector(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{48, 12}, {12, 8}, {1, 1}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			entry := testPackage("selected", "system", "arm64")
			model := inspectionModel(entry)
			model.Resize(size[0], size[1])
			api := &selectedPackageAPI{fetch: func(context.Context, string) (*v1.Batch, error) {
				return inspectionBatch(entry, &v1.PackageMetadata{
					Homepage: new("https://example.org/" + strings.Repeat("x", 42) + "/TAIL"),
				}), nil
			}}
			openInspection(t, model, api)
			model.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
			visible := model.View().Content
			if lipgloss.Width(visible) != size[0] || lipgloss.Height(visible) != size[1] {
				t.Fatal("selected metadata exceeded its terminal allocation")
			}
			if size[0] > 1 && !strings.Contains(visible, "TAIL") {
				t.Fatal("narrow inspector clipped the end of selected metadata instead of wrapping")
			}
		})
	}
}

func inspectionModel(entries ...packageEntry) *Model {
	model := New(nil)
	model.active, model.sessionEpoch, model.viewEpoch = true, 10, 3
	model.inventory = inventory{entries: entries, received: true, complete: true, coverageKnown: true}
	model.filter()
	model.Resize(80, 40)
	return model
}

func openInspection(t *testing.T, model *Model, api packageInspector) {
	t.Helper()
	model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	command := model.inspectPackage(t.Context(), api)
	if command == nil {
		t.Fatal("selected inspection did not start")
	}
	model.Update(command())
}

func inspectionBatch(entry packageEntry, metadata *v1.PackageMetadata) *v1.Batch {
	native := &v1.InstalledPackage{
		Provider:           entry.native.GetProvider(),
		Scope:              entry.native.GetScope(),
		NativeId:           entry.native.GetNativeId(),
		ProviderInstanceId: entry.native.GetProviderInstanceId(),
		NativeKind:         entry.native.GetNativeKind(),
		Name:               entry.native.GetName(),
		Version:            entry.native.Version,
		Architecture:       entry.native.Architecture,
		State:              entry.native.GetState(),
		DesiredState:       entry.native.GetDesiredState(),
		ErrorState:         entry.native.GetErrorState(),
		Metadata:           metadata,
	}
	return &v1.Batch{
		Records: []*v1.Record{{Id: entry.recordID, Value: &v1.Record_InstalledPackage{InstalledPackage: native}}},
	}
}

type selectedPackageAPI struct {
	fetch func(context.Context, string) (*v1.Batch, error)
	calls int
}

func (api *selectedPackageAPI) InspectPackage(ctx context.Context, recordID string) (*v1.Batch, error) {
	api.calls++
	return api.fetch(ctx, recordID)
}
