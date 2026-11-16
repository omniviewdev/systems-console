package packages

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func packagePresentationPrefix(label string) string {
	return ui.Description(&ui.Theme{}, label, "")
}

func packagePresentationValue(t *testing.T, lines []string, label string) string {
	t.Helper()
	prefix := packagePresentationPrefix(label)
	for _, line := range lines {
		plain := ansi.Strip(line)
		if value, found := strings.CutPrefix(plain, prefix); found {
			return value
		}
	}
	t.Fatalf("missing %s field", label)
	return ""
}

func assertPackagePresentationFields(t *testing.T, lines []string, fields map[string]string) {
	t.Helper()
	for label, want := range fields {
		if got := packagePresentationValue(t, lines, label); got != want {
			t.Errorf("%s evidence changed: got %q, want %q", label, got, want)
		}
	}
}

func assertPackagePresentationAbsent(t *testing.T, lines []string, labels ...string) {
	t.Helper()
	for _, label := range labels {
		prefix := packagePresentationPrefix(label)
		for _, line := range lines {
			plain := ansi.Strip(line)
			if strings.HasPrefix(plain, prefix) {
				t.Errorf("unobserved %s evidence appeared: %q", label, plain)
				break
			}
		}
	}
}

func assertPackagePresentationSafe(t *testing.T, lines []string, values ...string) {
	t.Helper()
	plain := ansi.Strip(strings.Join(lines, "\n"))
	for _, character := range plain {
		if unicode.IsControl(character) && character != '\n' || character == '\u202e' {
			t.Fatalf("native text emitted active control %U", character)
		}
	}
	for _, value := range values {
		if strings.Contains(plain, value) || !strings.Contains(plain, ui.Safe(value)) {
			t.Errorf("native control text was interpreted or escaped evidence disappeared: %q", value)
		}
	}
}

func TestPackagePresentationPreservesUnknownNativeEvidence(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"", "future-kind"} {
		t.Run(fmt.Sprintf("kind=%q", kind), func(t *testing.T) {
			t.Parallel()
			entry := testPackage("sample", "opaque-prefix", "arm64")
			entry.native.Provider = providerHomebrew
			entry.native.NativeId, entry.native.NativeKind = "formula/misleading", kind
			entry.native.State = "future-state"
			entry.native.Version, entry.native.Architecture = nil, new("")
			entry.native.DesiredState, entry.native.ErrorState = "", ""
			model := inspectionModel(entry)
			lines := model.detailLines()
			wantKind := kind
			if wantKind == "" {
				wantKind = unknownValue
			}
			assertPackagePresentationFields(t, lines, map[string]string{
				"Version": valueNotObserved, "Arch": "(empty)", "State": entry.native.GetState(), "Kind": wantKind,
			})
			assertPackagePresentationAbsent(t, lines, "Wanted", "Error", "Native ID", "Scope", "Revision")
			if strings.Contains(strings.Join(lines, "\n"), entry.native.GetNativeId()) {
				t.Fatal("opaque identity escaped diagnostics or supplied native kind")
			}
		})
	}
}

func TestPackagePresentationEscapesNativeValuesBeforeStyles(t *testing.T) {
	t.Parallel()
	unsafe := "native\x1b]52;c;secret\a\u202e\xff"
	entry := testPackage(unsafe, unsafe, unsafe)
	entry.native.Version, entry.native.NativeKind, entry.native.State = new(unsafe), unsafe, unsafe
	entry.native.NativeId, entry.native.ProviderInstanceId = unsafe, unsafe
	entry.native.DesiredState, entry.native.ErrorState = unsafe, unsafe
	entry.native.Description = new("first\n" + unsafe)
	entry.native.Metadata = &v1.PackageMetadata{
		Homepage: new(unsafe), SourceName: new(unsafe), SourceVersion: new(unsafe), Maintainer: new(unsafe),
		Section: new(unsafe), SourceTap: new(unsafe), PackageManagerVersion: new(unsafe),
		License: new(unsafe), SourceCommit: new(unsafe),
	}
	model := inspectionModel(entry)
	model.theme = ui.NewTheme(true, false)
	model.err, model.inventory.limitations = unsafe, []string{unsafe}
	detailLines := model.detailLines()
	if detailLines[0] != model.theme.Heading.Render(ui.Safe(entry.native.GetName())) {
		t.Fatal("package title lost trusted heading style or escaped native name")
	}
	descriptionFound := false
	for _, line := range detailLines {
		descriptionFound = descriptionFound || line == ui.Description(model.theme, "", unsafe)
	}
	if !descriptionFound {
		t.Fatal("native description lost escaping or trusted value style")
	}
	assertPackagePresentationSafe(t, detailLines, unsafe)
	assertPackagePresentationSafe(t, model.diagnosticsLines(), unsafe)
	assertPackagePresentationFields(t, detailLines, map[string]string{
		"Version": ui.Safe(unsafe), "Arch": ui.Safe(unsafe), "State": ui.Safe(unsafe), "Kind": ui.Safe(unsafe),
		"Homepage": ui.Safe(unsafe), "Source": ui.Safe(unsafe), "Source ver": ui.Safe(unsafe),
		"Maintainer": ui.Safe(unsafe), "Section": ui.Safe(unsafe), "Tap": ui.Safe(unsafe),
		"Manager": ui.Safe(unsafe), "License": ui.Safe(unsafe),
		"Wanted": ui.Safe(unsafe), "Error": ui.Safe(unsafe),
	})
	assertPackagePresentationFields(t, model.diagnosticsLines(), map[string]string{
		"Scope": ui.Safe(unsafe), "Native ID": ui.Safe(unsafe), "Instance": ui.Safe(unsafe), "Commit": ui.Safe(unsafe),
		"Error": ui.Safe(unsafe),
	})

	provider := testProvider(unsafe, unsafe)
	provider.ProviderFamily, provider.InstalledFormat, provider.InventoryBackend = unsafe, unsafe, unsafe
	provider.EngineVersion, provider.EngineVersionSource = new(unsafe), unsafe
	provider.FieldCapabilities = []*v1.PackageFieldCapability{{
		Field: unsafe, Support: v1.PackageFieldSupport_PACKAGE_FIELD_SUPPORT_CONDITIONALLY_RECORDED,
		Selectors: []string{unsafe}, Limitation: unsafe,
	}}
	provider.Limitations = []string{unsafe}
	model.providers.snapshot = providerSnapshot{
		entries:  []*v1.PackageProvider{provider},
		received: true,
		complete: true,
	}
	model.providers.err, model.diagnostics = unsafe, true
	lines := model.providerDetailLines()
	if lines[0] != model.theme.Heading.Render(ui.Safe(provider.GetProviderFamily())) {
		t.Fatal("provider title lost trusted heading style or escaped native family")
	}
	field := packagePresentationValue(t, lines, "Field")
	if !strings.Contains(field, ui.Safe(unsafe)) ||
		!strings.Contains(field, providerFieldLabel(provider.GetFieldCapabilities()[0].GetSupport())) {
		t.Fatal("provider field lost escaped name or native support state")
	}
	assertPackagePresentationSafe(t, lines, unsafe)
	assertPackagePresentationFields(t, lines, map[string]string{
		"Format": ui.Safe(unsafe), "Engine": ui.Safe(unsafe), "Engine src": ui.Safe(unsafe),
		"Selectors": ui.Safe(unsafe), "Scope": ui.Safe(unsafe), "Instance": ui.Safe(unsafe),
		"Backend": ui.Safe(unsafe), "Limit": ui.Safe(unsafe),
		"STALE": ui.Safe(unsafe),
	})
}

func TestPackageRecordedFlagsDoNotClaimHealth(t *testing.T) {
	t.Parallel()
	for _, provider := range []string{providerDpkg, providerAPK, providerHomebrew} {
		t.Run(provider, func(t *testing.T) {
			t.Parallel()
			entry := testPackage("sample", "scope", "arch")
			entry.native.Provider = provider
			entry.native.Metadata = &v1.PackageMetadata{
				InstalledSizeBytes: new(
					uint64(0),
				),
				InstalledAtUnixSeconds: new(int64(0)),
				BuildAtUnixSeconds:     new(int64(0)),
				InstalledOnRequest:     new(false),
				InstalledAsDependency:  new(false),
				BrokenFiles:            new(false),
				BrokenScripts:          new(false),
				BrokenXattrs:           new(false),
			}
			model := inspectionModel(entry)
			model.theme = ui.NewTheme(true, false)
			lines := model.detailLines()
			assertPackagePresentationFields(t, lines, map[string]string{
				"Size est.":  ui.Bytes(0),
				"Installed":  installedAtText(0),
				"Built":      installedAtText(0),
				"Requested":  nativeBoolean(false),
				"Dependency": nativeBoolean(false),
				"Bad files": nativeBoolean(
					false,
				),
				"Bad script": nativeBoolean(false),
				"Bad xattrs": nativeBoolean(false),
			})
			for _, label := range []string{"Requested", "Dependency", "Bad files", "Bad script", "Bad xattrs"} {
				neutral := ui.Description(model.theme, label, nativeBoolean(false))
				found := false
				for _, line := range lines {
					found = found || line == neutral
				}
				if !found {
					t.Errorf("recorded false %s gained a health color or lost presence", label)
				}
			}
			entry.native.Metadata = &v1.PackageMetadata{}
			assertPackagePresentationAbsent(t, model.detailLines(),
				"Size est.", "Installed", "Built", "Requested", "Dependency", "Bad files", "Bad script", "Bad xattrs")
		})
	}
}

func TestPackageStyledWrappingKeepsANSIAndBounds(t *testing.T) {
	t.Parallel()
	const unsafe = "native\x1b]52;c;secret\a\u202e"
	value := "\x1b[1;31m" + ui.Safe(strings.Repeat(unsafe, 4)) + "\x1b[0m"
	for _, width := range []int{0, 1, 8, 36, 78, 118} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			t.Parallel()
			lines := wrapInspectionLines([]string{value}, width)
			if !strings.Contains(strings.Join(lines, "\n"), "\x1b[1;31m") {
				t.Fatal("trusted ANSI disappeared or became printable escape text")
			}
			plain := ansi.Strip(strings.Join(lines, ""))
			if plain != ui.Safe(strings.Repeat(unsafe, 4)) {
				t.Fatal("wrapping changed escaped native evidence")
			}
			assertPackagePresentationWidth(t, lines, width)
			bounded := wrapInspectionLines([]string{strings.Repeat("x", maxInspectionLines*max(1, width)+1)}, width)
			if len(bounded) != maxInspectionLines {
				t.Fatal("detail line limit changed")
			}
			assertPackagePresentationWidth(t, bounded, width)
		})
	}
}

func TestPackageStyledInspectorFitsResponsiveAllocations(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 24}, {120, 40}, {48, 12}, {12, 8}, {1, 1}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			entry := testPackage("sample", "system", "arm64")
			model := inspectionModel(entry)
			model.theme = ui.NewTheme(true, false)
			model.Resize(size[0], size[1])
			api := &selectedPackageAPI{fetch: func(context.Context, string) (*v1.Batch, error) {
				return inspectionBatch(entry, &v1.PackageMetadata{
					Homepage:           new("https://example.org/" + strings.Repeat("path", 32)),
					InstalledOnRequest: new(false), InstalledSizeBytes: new(uint64(0)),
				}), nil
			}}
			openInspection(t, model, api)
			for _, key := range []tea.KeyPressMsg{{Code: tea.KeyEnd}, {Code: tea.KeyHome}, packageKey('d'), {Code: tea.KeyEnd}} {
				runPackageKey(model, key)
				view := model.View().Content
				if lipgloss.Width(view) != size[0] || lipgloss.Height(view) != size[1] {
					t.Fatal("styled inspector escaped responsive allocation")
				}
				if len(model.currentDetailLines()) > maxInspectionLines {
					t.Fatal("styled inspector escaped detail line limit")
				}
			}
			if api.calls != 1 || entry.native.GetMetadata() != nil {
				t.Fatal("presentation fetched again or copied selected metadata into inventory")
			}
		})
	}
}

func TestPackageDescriptionValuesShareOneColumn(t *testing.T) {
	t.Parallel()
	entry := testPackage("sample", "system", "arm64")
	entry.native.Version = new("1:2.0~rc1-3")
	entry.native.Metadata = &v1.PackageMetadata{
		Homepage: new("https://example.org"), SourceName: new("source-package"), SourceVersion: new("1:2.0"),
		Maintainer: new("Example Team"), InstalledOnRequest: new(false), InstalledAsDependency: new(true),
	}
	model := inspectionModel(entry)
	model.theme = ui.NewTheme(true, false)
	lines := model.detailLines()
	fields := map[string]string{
		"Version":    entry.native.GetVersion(),
		"Arch":       entry.native.GetArchitecture(),
		"Kind":       entry.native.GetNativeKind(),
		"Homepage":   entry.native.GetMetadata().GetHomepage(),
		"Source":     entry.native.GetMetadata().GetSourceName(),
		"Source ver": entry.native.GetMetadata().GetSourceVersion(),
		"Maintainer": entry.native.GetMetadata().GetMaintainer(),
		"Requested":  nativeBoolean(false),
		"Dependency": nativeBoolean(true),
	}
	assertPackagePresentationFields(t, lines, fields)
	valueColumn := -1
	for label, value := range fields {
		prefix := packagePresentationPrefix(label)
		for _, line := range lines {
			plain := ansi.Strip(line)
			if !strings.HasPrefix(plain, prefix) {
				continue
			}
			index := strings.Index(plain, value)
			if index <= len(label) {
				t.Fatal("description lost label-value separation")
			}
			column := ansi.StringWidth(plain[:index])
			if valueColumn < 0 {
				valueColumn = column
			} else if column != valueColumn {
				t.Fatal("package values no longer share one aligned column")
			}
		}
	}
}

func TestPackageRecordedIdentityPresenceStaysInDiagnostics(t *testing.T) {
	t.Parallel()
	entry := testPackage("sample", "system", "arm64")
	entry.native.Metadata = &v1.PackageMetadata{}
	model := inspectionModel(entry)
	unobserved := packagePresentationValue(t, model.detailLines(), "Fields")
	assertPackagePresentationAbsent(t, model.diagnosticsLines(), "Commit")
	entry.native.Metadata.SourceCommit = new("")
	assertPackagePresentationAbsent(t, model.detailLines(), "Commit")
	assertPackagePresentationFields(t, model.diagnosticsLines(), map[string]string{"Commit": "(empty)"})
	if packagePresentationValue(t, model.detailLines(), "Fields") == unobserved {
		t.Fatal("recorded identity-only metadata became an empty metadata object")
	}
	entry.native.Metadata.SourceCommit = new("native-source-commit")
	assertPackagePresentationFields(t, model.diagnosticsLines(), map[string]string{
		"Commit": entry.native.GetMetadata().GetSourceCommit(),
	})
}

func assertPackagePresentationWidth(t *testing.T, lines []string, width int) {
	t.Helper()
	for _, line := range lines {
		if ansi.StringWidth(line) > max(1, width) {
			t.Fatal("styled detail exceeded allocated cells")
		}
	}
}
