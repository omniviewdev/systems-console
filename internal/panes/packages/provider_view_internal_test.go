package packages

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestSelectedInventoryJoinsOnlyOpaqueProviderInstance(t *testing.T) {
	t.Parallel()
	entries := []packageEntry{
		testPackage("same", "prefix:/opt/homebrew", "arm64"),
		testPackage("same", "prefix:/usr/local", "arm64"),
		testPackage("same", "opaque-b", "arm64"),
		testPackage("same", "opaque-a", "arm64"),
	}
	for index := range entries {
		native := entries[index].native
		native.Provider, native.NativeKind = providerHomebrew, "formula"
		entries[index].key = qualifiedKey(native.GetProvider(), native.GetScope(), native.GetNativeId())
	}
	entries[0].native.ProviderInstanceId = "instance-a"
	entries[1].native.ProviderInstanceId = "instance-b"
	entries[3].native.ProviderInstanceId = "absent-instance"
	providerA, providerB := testProvider("instance-a", "opaque-a"), testProvider("instance-b", "opaque-b")
	providerA.ProviderFamily, providerB.ProviderFamily = providerHomebrew, providerHomebrew
	providerA.ReadStatus = v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_MISSING
	providerA.InstalledFormat, providerB.InstalledFormat = "format-a", "format-b"
	api := &packagePaneAPI{providers: providerPage(providerA, providerB)}
	model := inspectionModel(entries...)
	model.sdk, model.ctx = api, t.Context()
	runPackageKey(model, packageKey('v'))
	runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyEscape})
	missingStatus := ""
	for index := range entries {
		model.table.SetIndex(index, &model.rows)
		lines := model.detailLines()
		status := packagePresentationValue(t, lines, "Provider")
		assertPackagePresentationAbsent(t, lines, "Format", "Engine")
		model.diagnostics = true
		diagnostics := model.diagnosticsLines()
		model.diagnostics = false
		if index < 2 {
			provider := []*v1.PackageProvider{providerA, providerB}[index]
			if !strings.Contains(status, providerReadLabel(provider.GetReadStatus())) ||
				!strings.Contains(status, providerSupportLabel(provider.GetSupport())) {
				t.Fatal("selected installation joined another provider's read evidence")
			}
			assertPackagePresentationFields(t, diagnostics, map[string]string{
				"Format": provider.GetInstalledFormat(), "Engine": unknownValue,
			})
			continue
		}
		assertPackagePresentationAbsent(t, diagnostics, "Format", "Engine")
		if strings.Contains(status, providerReadLabel(providerB.GetReadStatus())) {
			t.Fatal("missing opaque link fell back to display family, name, or scope")
		}
		if index == 2 {
			missingStatus = status
			continue
		}
		if status == missingStatus {
			t.Fatal("missing link and absent linked instance became indistinguishable")
		}
	}
	if api.providerCalls != 1 || api.inspectionCalls != 0 || api.inventoryCalls != 0 ||
		entries[0].native.GetScope() != "prefix:/opt/homebrew" || entries[1].native.GetScope() != "prefix:/usr/local" {
		t.Fatal("moving inventory selection fetched evidence or changed Homebrew scopes")
	}
}

func TestProviderFieldsKeepOptionalAndUnknownEvidenceDistinct(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		engine *string
		limits *v1.PackageProviderLimits
		name   string
	}{
		{name: "unobserved"},
		{name: "recorded empty and zero", engine: new(""), limits: &v1.PackageProviderLimits{}},
		{name: "direct engine evidence", engine: new("3.0.9")},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			provider := testProvider("instance", "scope")
			provider.InstalledFormat, provider.EngineVersion, provider.Limits = "APK text format", test.engine, test.limits
			api := &packagePaneAPI{inventory: testPage("sample", "revision"), providers: providerPage(provider)}
			model := providerModel(t, api)
			runPackageKey(model, packageKey('v'))
			runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyEnter})
			lines := model.providerDetailLines()
			wantEngine := unknownValue
			if test.engine != nil {
				wantEngine = optionalText(test.engine)
			}
			assertPackagePresentationFields(t, lines, map[string]string{
				"Engine": wantEngine, "Format": provider.GetInstalledFormat(), "Fields": unknownValue,
			})
			assertPackagePresentationAbsent(t, lines, "Engine src", "Limits", "Discovery", "Inventory", "Result")
			runPackageKey(model, packageKey('d'))
			diagnostics := model.providerDetailLines()
			if test.engine == nil {
				assertPackagePresentationAbsent(t, diagnostics, "Engine src")
			} else {
				assertPackagePresentationFields(t, diagnostics, map[string]string{"Engine src": unknownValue})
			}
			assertProviderReadBudgets(t, diagnostics, test.limits)
		})
	}
}

func TestProviderFieldContractsDoNotClaimPerPackagePresence(t *testing.T) {
	t.Parallel()
	provider := testProvider("instance", "scope")
	provider.FieldCapabilities = []*v1.PackageFieldCapability{
		{Field: "name", Support: v1.PackageFieldSupport_PACKAGE_FIELD_SUPPORT_SUPPORTED},
		{
			Field:   "metadata.license",
			Support: v1.PackageFieldSupport_PACKAGE_FIELD_SUPPORT_CONDITIONALLY_RECORDED,
			Selectors: []string{
				"metadata",
				"installed_package.metadata",
			},
			Limitation: "Recorded only when present in installed metadata",
		},
		{Field: "metadata.installed_on_request", Support: v1.PackageFieldSupport_PACKAGE_FIELD_SUPPORT_UNSUPPORTED},
		{Field: "future.field", Support: v1.PackageFieldSupport_PACKAGE_FIELD_SUPPORT_UNSPECIFIED},
	}
	provider.Limits = &v1.PackageProviderLimits{
		DiscoveryReadBytes: 4096, MaxProviderInstances: 16, InventoryInputBytes: 1 << 20,
		InventoryRecords: 65536, InventoryResultBytes: 8 << 20, CollectionTimeoutMs: 15000,
	}
	api := &packagePaneAPI{inventory: testPage("sample", "revision"), providers: providerPage(provider)}
	model := providerModel(t, api)
	runPackageKey(model, packageKey('v'))
	runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyEnter})
	runPackageKey(model, packageKey('d'))
	lines := model.providerDetailLines()
	for _, field := range provider.GetFieldCapabilities() {
		fieldLines := model.appendProviderFields(nil, []*v1.PackageFieldCapability{field}, true)
		value := packagePresentationValue(t, fieldLines, "Field")
		if !strings.Contains(value, field.GetField()) ||
			!strings.Contains(value, providerFieldLabel(field.GetSupport())) {
			t.Fatal("provider field lost its native name or support state")
		}
		selectors := packagePresentationValue(t, fieldLines, "Selectors")
		if len(field.GetSelectors()) == 0 && selectors != "none" {
			t.Fatal("provider field invented selector support")
		}
		for _, selector := range field.GetSelectors() {
			if !strings.Contains(selectors, selector) {
				t.Fatal("provider field lost an explicit selector")
			}
		}
	}
	assertProviderReadBudgets(t, lines, provider.GetLimits())
	if !strings.Contains(packagePresentationValue(t, lines, "Authority"), "≠") {
		t.Fatal("provider read evidence implied management authority")
	}
	runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyEscape})
	assertPackagePresentationAbsent(t, model.detailLines(), "License")
	if api.inspectionCalls != 0 {
		t.Fatal("conditional provider capability became a selected package value")
	}
}

func TestProviderReadSupportAndEmptyCoverageStayDistinct(t *testing.T) {
	t.Parallel()
	provider := testProvider("missing-native", "scope")
	provider.ReadStatus = v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_MISSING
	api := &packagePaneAPI{inventory: testPage("sample", "revision"), providers: providerPage(provider)}
	model := providerModel(t, api)
	runPackageKey(model, packageKey('v'))
	view := model.View().Content
	if !strings.Contains(view, "missing") || !strings.Contains(view, "supported") ||
		strings.Contains(view, "No provider instances") {
		t.Fatal("supported collector with missing native metadata became unsupported or empty")
	}
	api.providerFetch = func(context.Context) (*v1.Batch, error) { return nil, errors.New("connection lost") }
	runPackageKey(model, packageKey('r'))
	runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !strings.Contains(model.View().Content, "STALE") ||
		!strings.Contains(strings.Join(model.providerDetailLines(), "\n"), "connection lost") {
		t.Fatal("failed refresh hid stale provider evidence or its error")
	}
	runPackageKey(model, packageKey('q'))
	api.providerFetch, api.providers = nil, providerPage()
	runPackageKey(model, packageKey('r'))
	if !strings.Contains(model.View().Content, "0 providers") ||
		!strings.Contains(model.View().Content, "No provider instances within native coverage") {
		t.Fatal("successful known empty discovery did not clear stale evidence")
	}
	api.providers.Metadata.EnumerationComplete = nil
	runPackageKey(model, packageKey('r'))
	if !strings.Contains(model.View().Content, "PARTIAL") ||
		!strings.Contains(model.View().Content, "partial coverage") {
		t.Fatal("unknown discovery coverage appeared as healthy empty")
	}
}

func TestProviderPageNeverFollowsContinuationOrExceedsBound(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		page *v1.Batch
		name string
	}{
		{name: "continuation", page: &v1.Batch{NextCursor: "unexpected-next"}},
		{name: "too many", page: providerPage(makeTestProviders(maxProviderInstances + 1)...)},
		{name: "missing result"},
		{name: "missing identity", page: providerPage(&v1.PackageProvider{})},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			api := &packagePaneAPI{providers: test.page}
			result, err := readProviderSnapshot(t.Context(), api)
			if err == nil || result.received || api.providerCalls != 1 || api.inventoryCalls != 0 {
				t.Fatal("invalid bounded provider page was accepted, retried, or replaced with inventory")
			}
		})
	}
}

func TestProviderBrowserFitsResponsiveAllocationsAndBoundsDetails(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{80, 24}, {120, 40}, {180, 48}, {48, 12}, {12, 4}, {1, 1}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			providers := oversizedFieldProviders()
			api := &packagePaneAPI{inventory: testPage("sample", "revision"), providers: providerPage(providers...)}
			model := providerModel(t, api)
			model.theme = ui.NewTheme(true, false)
			model.Resize(size[0], size[1])
			runPackageKey(model, packageKey('v'))
			runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyEnd})
			check := func() {
				t.Helper()
				view := model.View().Content
				if lipgloss.Width(view) != size[0] || lipgloss.Height(view) != size[1] {
					t.Fatalf(
						"provider allocation %dx%d produced %dx%d",
						size[0],
						size[1],
						lipgloss.Width(view),
						lipgloss.Height(view),
					)
				}
			}
			check()
			if size[0] >= 80 && !strings.Contains(model.View().Content, "scope-15") {
				t.Fatal("selected last provider scrolled outside visible table")
			}
			runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyEnter})
			check()
			lines := model.currentDetailLines()
			if len(lines) > maxInspectionLines {
				t.Fatal("provider details exceeded line bound")
			}
			assertPackagePresentationSafe(t, lines)
			runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyEnd})
			check()
			runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyEscape})
			check()
			if api.providerCalls != 1 || api.inventoryCalls != 1 || api.inspectionCalls != 0 {
				t.Fatal("responsive rendering or navigation started extra native reads")
			}
		})
	}
}

func oversizedFieldProviders() []*v1.PackageProvider {
	providers := makeTestProviders(maxProviderInstances)
	selected := providers[len(providers)-1]
	for range maxProviderFields + 1 {
		selected.FieldCapabilities = append(selected.FieldCapabilities, &v1.PackageFieldCapability{
			Field:      strings.Repeat("metadata.field", maxMetadataBytes),
			Support:    v1.PackageFieldSupport_PACKAGE_FIELD_SUPPORT_CONDITIONALLY_RECORDED,
			Selectors:  []string{"metadata", "installed_package.metadata", "one", "two", "omitted"},
			Limitation: "unsafe\x1b]52;c;secret\a\u202e" + strings.Repeat("native limit ", maxMetadataBytes),
		})
	}
	return providers
}

func makeTestProviders(count int) []*v1.PackageProvider {
	providers := make([]*v1.PackageProvider, 0, count)
	for index := range count {
		providers = append(providers, testProvider(fmt.Sprintf("instance-%d", index), fmt.Sprintf("scope-%02d", index)))
	}
	return providers
}

func TestProviderZeroStatusDoesNotImplyReadPermission(t *testing.T) {
	t.Parallel()
	provider := &v1.PackageProvider{ProviderInstanceId: "instance", ProviderFamily: "future", Scope: "scope"}
	api := &packagePaneAPI{inventory: testPage("sample", "revision"), providers: providerPage(provider)}
	model := providerModel(t, api)
	runPackageKey(model, packageKey('v'))
	runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyEnter})
	assertPackagePresentationFields(t, model.providerDetailLines(), map[string]string{
		"Support": unknownValue, "Read": unknownValue,
	})
	provider.Support = v1.PackageProviderSupport_PACKAGE_PROVIDER_SUPPORT_SUPPORTED
	provider.ReadStatus = v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_DENIED
	runPackageKey(model, packageKey('r'))
	assertPackagePresentationFields(t, model.providerDetailLines(), map[string]string{
		"Support": "supported", "Read": "denied",
	})
}

func assertProviderReadBudgets(t *testing.T, lines []string, limits *v1.PackageProviderLimits) {
	t.Helper()
	if limits == nil {
		assertPackagePresentationFields(t, lines, map[string]string{"Limits": unknownValue})
		assertPackagePresentationAbsent(t, lines, "Discovery", "Inventory", "Result")
		return
	}
	assertPackagePresentationAbsent(t, lines, "Limits")
	for _, budget := range []struct {
		label string
		bytes uint64
		count uint32
	}{
		{label: "Discovery", bytes: limits.GetDiscoveryReadBytes(), count: limits.GetMaxProviderInstances()},
		{label: "Inventory", bytes: limits.GetInventoryInputBytes(), count: limits.GetInventoryRecords()},
		{label: "Result", bytes: limits.GetInventoryResultBytes(), count: limits.GetCollectionTimeoutMs()},
	} {
		value := packagePresentationValue(t, lines, budget.label)
		if !strings.Contains(value, ui.Bytes(budget.bytes)) ||
			!strings.Contains(value, strconv.FormatUint(uint64(budget.count), 10)) {
			t.Fatal("provider read budget lost native byte or count evidence")
		}
	}
}
