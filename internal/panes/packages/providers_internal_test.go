package packages

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
)

func TestProviderFetchIsExplicitAndViewLocal(t *testing.T) {
	t.Parallel()
	first, second := testPage("sample-one", "revision"), testPage("sample-two", "revision")
	first.Records = append(first.Records, second.GetRecords()...)
	providerA, providerB := testProvider("instance-a", "scope-a"), testProvider("instance-b", "scope-b")
	api := &packagePaneAPI{inventory: first, providers: providerPage(providerA, providerB)}
	api.selectedFetch = func(_ context.Context, recordID string) (*v1.Batch, error) {
		return selectedProviderMetadata(first, recordID)
	}
	model := providerModel(t, api)
	model.query = "sample"
	model.filter()
	runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyDown})
	selection := model.table.Selected()
	for _, key := range []tea.KeyPressMsg{
		packageKey('5'), packageKey('?'), packageKey('/'), packageKey('v'), packageKey('r'),
		{Code: tea.KeyEscape},
		packageKey('d'), packageKey('d'),
	} {
		runPackageKey(model, key)
	}
	if api.providerCalls != 0 || api.inventoryCalls != 1 || model.CapturesInput() || model.query != "sample" {
		t.Fatal("loaded browsing, filter input, or diagnostics started provider discovery")
	}
	runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if api.inspectionCalls != 1 || api.providerCalls != 0 {
		t.Fatal("selected metadata implicitly loaded providers")
	}
	runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyEscape})
	runPackageKey(model, packageKey('r'))
	if api.inventoryCalls != 2 || api.providerCalls != 0 || model.table.Selected() != selection {
		t.Fatal("inventory refresh changed selection or requested provider evidence")
	}
	runPackageKey(model, packageKey('v'))
	if !model.providerView || model.CapturesInput() || api.providerCalls != 1 || api.inventoryCalls != 2 {
		t.Fatal("explicit provider view failed or captured root keys")
	}
	runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyDown})
	providerSelection := model.providers.table.Selected()
	runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyEnter})
	if model.CapturesInput() || api.providerCalls != 1 || api.inspectionCalls != 1 {
		t.Fatal("read-only provider fields captured root keys or fetched native enrichment")
	}
	api.providers = providerPage(providerB, providerA)
	runPackageKey(model, packageKey('r'))
	if api.providerCalls != 2 || api.inventoryCalls != 2 || api.inspectionCalls != 1 ||
		model.providers.table.Selected() != providerSelection || model.providers.table.Index() != 0 {
		t.Fatal("provider-only refresh lost opaque selection or refreshed another view")
	}
	runPackageKey(model, tea.KeyPressMsg{Code: tea.KeyEscape})
	if model.providerView || model.CapturesInput() || model.query != "sample" ||
		model.table.Selected() != selection || api.inventoryCalls != 2 {
		t.Fatal("provider Escape did not restore unchanged inventory")
	}
	checkUnenrichedInventory(t, model)
}

func checkUnenrichedInventory(t *testing.T, model *Model) {
	t.Helper()
	for _, entry := range model.inventory.entries {
		if entry.native.GetMetadata() != nil || entry.native.Description != nil {
			t.Fatal("selected or provider evidence enriched inventory records")
		}
	}
}

func selectedProviderMetadata(page *v1.Batch, recordID string) (*v1.Batch, error) {
	for _, record := range page.GetRecords() {
		if record.GetId() == recordID {
			native := record.GetInstalledPackage()
			return inspectionBatch(packageEntry{
				native: native, recordID: recordID,
				key: qualifiedKey(native.GetProvider(), native.GetScope(), native.GetNativeId()),
			}, &v1.PackageMetadata{Homepage: new("https://selected.example")}), nil
		}
	}
	return nil, errors.New("selected record not loaded")
}

func TestProviderEpochsRejectLateRequestsAndReturnedViews(t *testing.T) {
	t.Parallel()
	api := &packagePaneAPI{
		inventory: testPage("sample", "revision"),
		providers: providerPage(testProvider("old", "scope")),
	}
	model := providerModel(t, api)
	_, command := model.Update(packageKey('v'))
	if command == nil {
		t.Fatal("provider read did not start")
	}
	old, ok := command().(packageProvidersMsg)
	if !ok {
		t.Fatal("provider command returned wrong message")
	}
	api.providers = providerPage(testProvider("current", "scope"))
	_, command = model.Update(packageKey('r'))
	if command == nil {
		t.Fatal("provider refresh did not start")
	}
	current, ok := command().(packageProvidersMsg)
	if !ok {
		t.Fatal("provider refresh returned wrong message")
	}
	requestOnly, sessionOnly := old, current
	requestOnly.viewEpoch = current.viewEpoch
	sessionOnly.sessionEpoch--
	for _, late := range []packageProvidersMsg{old, requestOnly, sessionOnly} {
		model.Update(late)
		if !model.providers.loading || model.providers.snapshot.received {
			t.Fatal("stale session, view, or request ended the active read")
		}
	}
	model.Update(current)
	model.Update(old)
	if model.selectedProvider().GetProviderInstanceId() != "current" {
		t.Fatal("late result replaced current provider evidence")
	}
	runPackageKey(model, packageKey('v'))
	model.Update(current)
	if model.providerView || model.providers.loading {
		t.Fatal("late provider result reopened an abandoned view")
	}
	api.providers = providerPage(testProvider("returned", "scope"))
	_, command = model.Update(packageKey('v'))
	model.Update(current)
	if !model.providers.loading || model.selectedProvider().GetProviderInstanceId() != "current" {
		t.Fatal("late prior view replaced the returned view's pending evidence")
	}
	finishPackageCommand(t, model, command)
	if model.selectedProvider().GetProviderInstanceId() != "returned" {
		t.Fatal("fresh returned-view evidence was lost")
	}
}

func TestProviderReadCancelsSynchronouslyOnAbandonment(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		abandon func(*Model)
		name    string
	}{
		{name: "toggle", abandon: func(model *Model) { model.Update(packageKey('v')) }},
		{name: "escape", abandon: func(model *Model) { model.Update(tea.KeyPressMsg{Code: tea.KeyEscape}) }},
		{name: "close", abandon: func(model *Model) { model.Close() }},
		{name: "rebind", abandon: func(model *Model) { model.Bind(nil) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			api := &packagePaneAPI{inventory: testPage("sample", "revision")}
			model := providerModel(t, api)
			api.providerFetch = func(ctx context.Context) (*v1.Batch, error) {
				test.abandon(model)
				if !errors.Is(ctx.Err(), context.Canceled) {
					t.Fatal("abandoned provider read retained a live request context")
				}
				return providerPage(testProvider("late", "scope")), nil
			}
			_, command := model.Update(packageKey('v'))
			finishPackageCommand(t, model, command)
			if model.providers.loading || model.providers.snapshot.received {
				t.Fatal("canceled native read reached the abandoned provider view")
			}
		})
	}
}

func TestProviderRebindDropsOldHostEvidence(t *testing.T) {
	t.Parallel()
	oldAPI := &packagePaneAPI{
		inventory: testPage("old-package", "revision"),
		providers: providerPage(testProvider("old-host", "scope")),
	}
	model := providerModel(t, oldAPI)
	_, command := model.Update(packageKey('v'))
	if command == nil {
		t.Fatal("old provider read did not start")
	}
	late := command()
	model.Bind(nil)
	if model.providers.snapshot.received || model.rows.Len() != 0 || model.active {
		t.Fatal("rebind retained old host facts")
	}
	api := &packagePaneAPI{
		inventory: testPage("new-package", "revision"),
		providers: providerPage(testProvider("new-host", "scope")),
	}
	model.sdk, model.ctx, model.active, model.sessionEpoch = api, t.Context(), true, 99
	finishPackageCommand(t, model, model.refresh())
	runPackageKey(model, packageKey('v'))
	model.Update(late)
	if model.selectedProvider().GetProviderInstanceId() != "new-host" ||
		model.inventory.entries[0].native.GetName() != "new-package" {
		t.Fatal("previous host replaced rebound provider or inventory evidence")
	}
}

func TestProviderViewCancelsPendingInventoryWithoutFallback(t *testing.T) {
	t.Parallel()
	api := &packagePaneAPI{
		inventory: testPage("late-package", "revision"),
		providers: providerPage(testProvider("native", "scope")),
	}
	model := New(nil)
	model.sdk, model.ctx, model.active, model.sessionEpoch = api, t.Context(), true, 10
	inventoryCommand := model.refresh()
	_, providerCommand := model.Update(packageKey('v'))
	finishPackageCommand(t, model, inventoryCommand)
	if model.inventory.received || !model.providers.loading || model.providers.err != "" {
		t.Fatal("late inventory was accepted or changed provider request status")
	}
	finishPackageCommand(t, model, providerCommand)
	if model.selectedProvider().GetProviderInstanceId() != "native" || api.inventoryCalls != 1 {
		t.Fatal("provider discovery fetched or substituted installed inventory")
	}
}

func TestProviderUnknownBrokerIsNotHealthyEmptyOrInventoryFallback(t *testing.T) {
	t.Parallel()
	api := &packagePaneAPI{inventory: testPage("sample", "revision")}
	api.providerFetch = func(context.Context) (*v1.Batch, error) {
		return nil, &client.Error{Code: v1.Code_UNSUPPORTED, Message: "unknown probe packages.providers"}
	}
	model := providerModel(t, api)
	_, command := model.Update(packageKey('v'))
	if !strings.Contains(model.View().Content, "READING") ||
		strings.Contains(model.View().Content, "No provider instances") {
		t.Fatal("loading appeared as an empty provider inventory")
	}
	finishPackageCommand(t, model, command)
	view := model.View().Content
	if !model.providerView || model.providers.snapshot.received || api.inventoryCalls != 1 ||
		!strings.Contains(view, "UNAVAILABLE") || !strings.Contains(view, "unsupported by this broker") ||
		strings.Contains(view, "No provider instances") {
		t.Fatal("unknown older broker became healthy empty or silently fell back to inventory")
	}
	runPackageKey(model, packageKey('v'))
	if model.providerView || model.rows.Len() != 1 || api.inventoryCalls != 1 {
		t.Fatal("return from unsupported providers reread or lost inventory")
	}
}

func providerModel(t *testing.T, api *packagePaneAPI) *Model {
	t.Helper()
	model := New(nil)
	model.sdk, model.ctx, model.active, model.sessionEpoch = api, t.Context(), true, 10
	model.Resize(80, 24)
	finishPackageCommand(t, model, model.refresh())
	return model
}

func finishPackageCommand(t *testing.T, model *Model, command tea.Cmd) {
	t.Helper()
	if command == nil {
		t.Fatal("expected explicit native read")
	}
	model.Update(command())
}

func runPackageKey(model *Model, key tea.KeyPressMsg) {
	_, command := model.Update(key)
	if command != nil {
		model.Update(command())
	}
}

func packageKey(character rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: character, Text: string(character)}
}

func testProvider(instanceID, scope string) *v1.PackageProvider {
	return &v1.PackageProvider{
		ProviderInstanceId: instanceID, ProviderFamily: providerDpkg, Scope: scope,
		InventoryBackend: "dpkg-status", InstalledFormat: "Debian status paragraphs",
		Support:    v1.PackageProviderSupport_PACKAGE_PROVIDER_SUPPORT_SUPPORTED,
		ReadStatus: v1.PackageProviderReadStatus_PACKAGE_PROVIDER_READ_STATUS_READABLE,
	}
}

func providerPage(providers ...*v1.PackageProvider) *v1.Batch {
	batch := &v1.Batch{Metadata: &v1.Metadata{Source: "native-provider-evidence", EnumerationComplete: new(true)}}
	for _, provider := range providers {
		batch.Records = append(batch.Records, &v1.Record{
			Id: provider.GetProviderInstanceId(), Value: &v1.Record_PackageProvider{PackageProvider: provider},
		})
	}
	return batch
}

type packagePaneAPI struct {
	inventory       *v1.Batch
	providers       *v1.Batch
	providerFetch   func(context.Context) (*v1.Batch, error)
	selectedFetch   func(context.Context, string) (*v1.Batch, error)
	inventoryCalls  int
	providerCalls   int
	inspectionCalls int
}

func (api *packagePaneAPI) Packages(context.Context) (*v1.Batch, error) {
	api.inventoryCalls++
	return api.inventory, nil
}

func (*packagePaneAPI) Call(context.Context, *v1.Request) (*v1.Batch, error) {
	return nil, errors.New("unexpected inventory continuation")
}

func (api *packagePaneAPI) InspectPackage(ctx context.Context, recordID string) (*v1.Batch, error) {
	api.inspectionCalls++
	if api.selectedFetch == nil {
		return nil, errors.New("unexpected selected inspection")
	}
	return api.selectedFetch(ctx, recordID)
}

func (api *packagePaneAPI) PackageProviders(ctx context.Context) (*v1.Batch, error) {
	api.providerCalls++
	if api.providerFetch != nil {
		return api.providerFetch(ctx)
	}
	return api.providers, nil
}

func TestProviderRefreshCancelsPriorNativeRead(t *testing.T) {
	t.Parallel()
	api := &packagePaneAPI{inventory: testPage("sample", "revision")}
	model := providerModel(t, api)
	var replacement tea.Cmd
	api.providerFetch = func(ctx context.Context) (*v1.Batch, error) {
		_, replacement = model.Update(packageKey('r'))
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatal("refresh left the prior provider request live")
		}
		return providerPage(testProvider("abandoned", "scope")), nil
	}
	_, command := model.Update(packageKey('v'))
	finishPackageCommand(t, model, command)
	if !model.providers.loading || model.providers.snapshot.received {
		t.Fatal("prior provider request cleared or replaced its pending refresh")
	}
	api.providerFetch, api.providers = nil, providerPage(testProvider("replacement", "scope"))
	finishPackageCommand(t, model, replacement)
	if model.selectedProvider().GetProviderInstanceId() != "replacement" ||
		api.providerCalls != 2 || api.inventoryCalls != 1 {
		t.Fatal("replacement provider request was lost or refreshed inventory")
	}
}
