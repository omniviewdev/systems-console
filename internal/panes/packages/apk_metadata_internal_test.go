package packages

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

func TestAPKSelectedMetadataKeepsNativeEvidence(t *testing.T) {
	t.Parallel()
	entry := testAPKEntry()
	entry.native.ErrorState = "fx"
	metadata := &v1.PackageMetadata{
		Homepage: new(
			"https://example.org/apk",
		),
		SourceName:         new("source-origin"),
		License:            new("MIT AND BSD-2-Clause"),
		SourceCommit:       new("ab12cd34"),
		BuildAtUnixSeconds: new(int64(1700000000)),
		BrokenFiles:        new(true),
		BrokenScripts:      new(false),
		BrokenXattrs:       new(true),
	}
	model := inspectionModel(entry)
	api := &selectedPackageAPI{fetch: func(context.Context, string) (*v1.Batch, error) {
		return inspectionBatch(entry, metadata), nil
	}}
	openInspection(t, model, api)
	lines := model.detailLines()
	assertPackagePresentationFields(t, lines, map[string]string{
		"Kind": entry.native.GetNativeKind(), "Version": entry.native.GetVersion(),
		"Arch": entry.native.GetArchitecture(), "State": entry.native.GetState(), "Error": entry.native.GetErrorState(),
		"Origin": metadata.GetSourceName(), "License": metadata.GetLicense(),
		"Built":     installedAtText(metadata.GetBuildAtUnixSeconds()),
		"Bad files": nativeBoolean(metadata.GetBrokenFiles()), "Bad script": nativeBoolean(metadata.GetBrokenScripts()),
		"Bad xattrs": nativeBoolean(metadata.GetBrokenXattrs()),
	})
	assertPackagePresentationAbsent(t, lines, "Requested", "Dependency", "Wanted", "Source", "Installed", "Commit")
	assertPackagePresentationFields(
		t,
		model.diagnosticsLines(),
		map[string]string{"Commit": metadata.GetSourceCommit()},
	)
	cells := make([]string, 4)
	model.rows.Cells(0, cells)
	if cells[1] != "1:2.0_rc1-r3" || cells[2] != "x86_64" || cells[3] != stateBroken ||
		!matches(entry.native, stateBroken) || entry.native.GetMetadata() != nil {
		t.Fatal("APK broken classification, native version/architecture, or cheap inventory changed")
	}
}

func TestAPKOptionalMetadataPreservesMissingEmptyFalseAndZero(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name        string
		metadata    *v1.PackageMetadata
		want        map[string]string
		diagnostics map[string]string
		absent      []string
	}{
		{
			name: "missing metadata", want: map[string]string{"Metadata": "not observed"},
			absent: []string{"License", "Origin", "Commit", "Built", "Bad files", "Bad script", "Bad xattrs"},
		},
		{
			name: "missing fields", metadata: &v1.PackageMetadata{}, want: map[string]string{"Fields": "not observed"},
			absent: []string{"License", "Origin", "Commit", "Built", "Bad files", "Bad script", "Bad xattrs"},
		},
		{
			name: "recorded empty false and zero",
			metadata: &v1.PackageMetadata{
				License: new(""), SourceName: new(""), SourceCommit: new(""), BuildAtUnixSeconds: new(int64(0)),
				BrokenFiles: new(false), BrokenScripts: new(false), BrokenXattrs: new(false),
			},
			want: map[string]string{
				"License": "(empty)", "Origin": "(empty)", "Built": installedAtText(0),
				"Bad files": nativeBoolean(false), "Bad script": nativeBoolean(false), "Bad xattrs": nativeBoolean(false),
			},
			diagnostics: map[string]string{"Commit": "(empty)"},
			absent:      []string{"Fields", "Requested", "Dependency", "Commit"},
		},
		{
			name: "wide build time", metadata: &v1.PackageMetadata{BuildAtUnixSeconds: new(int64(math.MaxInt64))},
			want: map[string]string{"Built": "9223372036854775807 Unix seconds"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			entry := testAPKEntry()
			model := inspectionModel(entry)
			api := &selectedPackageAPI{fetch: func(context.Context, string) (*v1.Batch, error) {
				return inspectionBatch(entry, test.metadata), nil
			}}
			openInspection(t, model, api)
			lines := model.detailLines()
			assertPackagePresentationFields(t, lines, test.want)
			diagnostics := model.diagnosticsLines()
			assertPackagePresentationFields(t, diagnostics, test.diagnostics)
			if test.metadata == nil || test.metadata.SourceCommit == nil {
				assertPackagePresentationAbsent(t, diagnostics, "Commit")
			}
			assertPackagePresentationAbsent(t, lines, test.absent...)
		})
	}
}

func TestAPKNativeFlagsDoNotInheritDPKGSelectionRules(t *testing.T) {
	t.Parallel()
	for _, flags := range []string{"", "f", "s", "x", "fsx"} {
		t.Run("flags="+flags, func(t *testing.T) {
			t.Parallel()
			entry := testAPKEntry()
			entry.native.ErrorState = flags
			entry.native.DesiredState = "hold"
			model := inspectionModel(entry)
			want := stateInstalled
			if flags != "" {
				want = stateBroken
			}
			if stateClass(entry.native) != want || tableState(entry.native) != want ||
				strings.Contains(strings.Join(model.detailLines(), "\n"), "installed (held)") {
				t.Fatal("APK native flags lost error classification or inherited dpkg hold semantics")
			}
		})
	}
}

func TestAPKMetadataFitsResponsiveInspectorAndEscapesControls(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 24}, {120, 40}, {180, 48}, {48, 12}, {12, 8}, {1, 1}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			entry := testAPKEntry()
			model := inspectionModel(entry)
			model.Resize(size[0], size[1])
			api := &selectedPackageAPI{fetch: func(context.Context, string) (*v1.Batch, error) {
				return inspectionBatch(entry, &v1.PackageMetadata{
					License:      new("MIT\x1b]52;c;secret\a"),
					SourceName:   new("origin\u202e"),
					SourceCommit: new(strings.Repeat("a", maxPackageFieldBytes) + "TAIL"),
					BuildAtUnixSeconds: new(
						int64(0),
					),
					BrokenFiles:   new(false),
					BrokenScripts: new(false),
					BrokenXattrs:  new(false),
				}), nil
			}}
			openInspection(t, model, api)
			assertPackagePresentationSafe(t, model.currentDetailLines())
			for _, key := range []tea.KeyPressMsg{{Code: tea.KeyEnd}, {Code: tea.KeyHome}, {Code: tea.KeyEscape}} {
				runPackageKey(model, key)
				view := model.View().Content
				if lipgloss.Width(view) != size[0] || lipgloss.Height(view) != size[1] {
					t.Fatalf("APK inspector exceeded %dx%d allocation", size[0], size[1])
				}
			}
		})
	}
}

func TestSelectedInspectionRejectsProviderInstanceRebind(t *testing.T) {
	t.Parallel()
	entry := testAPKEntry()
	entry.native.ProviderInstanceId = "original-instance"
	api := &selectedPackageAPI{fetch: func(context.Context, string) (*v1.Batch, error) {
		batch := inspectionBatch(entry, &v1.PackageMetadata{License: new("MIT")})
		batch.Records[0].GetInstalledPackage().ProviderInstanceId = "replacement-instance"
		return batch, nil
	}}
	result, err := readPackageInspection(t.Context(), api, &entry)
	if err == nil || result.native != nil || !strings.Contains(err.Error(), "identity changed") {
		t.Fatal("selected inspection silently rebound inventory to a different provider instance")
	}
}

func testAPKEntry() packageEntry {
	entry := testPackage("sample", "system:layer:0", "x86_64")
	entry.native.Provider, entry.native.NativeKind = providerAPK, "apk"
	entry.native.NativeId, entry.native.Version = "sample", new("1:2.0_rc1-r3")
	entry.native.DesiredState, entry.native.ErrorState = "", ""
	entry.key = qualifiedKey(entry.native.GetProvider(), entry.native.GetScope(), entry.native.GetNativeId())
	entry.recordID = "record:" + entry.key
	return entry
}
