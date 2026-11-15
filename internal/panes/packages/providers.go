package packages

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxProviderInstances = 16
	providerFamilyWidth  = 10
	providerReadWidth    = 12
	providerSupportWidth = 11
)

type packageProviderClient interface {
	PackageProviders(context.Context) (*v1.Batch, error)
}

type providerSnapshot struct {
	entries     []*v1.PackageProvider
	limitations []string
	received    bool
	complete    bool
	partial     bool
}

type providerBrowser struct {
	table        *ui.Table
	cancel       context.CancelFunc
	err          string
	snapshot     providerSnapshot
	requestEpoch uint64
	errCode      v1.Code
	loading      bool
}

type packageProvidersMsg struct {
	err          error
	result       providerSnapshot
	sessionEpoch uint64
	viewEpoch    viewEpoch
	requestEpoch uint64
}

func newProviderBrowser() providerBrowser {
	return providerBrowser{table: ui.NewTable(
		ui.Column{Title: "Family", Width: providerFamilyWidth},
		ui.Column{Title: "Scope"},
		ui.Column{Title: "Read", Width: providerReadWidth},
		ui.Column{Title: "Support", Width: providerSupportWidth},
	)}
}

func (browser *providerBrowser) stop() {
	if browser.cancel != nil {
		browser.cancel()
		browser.cancel = nil
	}
	browser.requestEpoch++
	browser.loading = false
}

func (browser *providerBrowser) clear() {
	browser.stop()
	browser.snapshot = providerSnapshot{}
	browser.err, browser.errCode = "", v1.Code_OK
	browser.table.Sync(&browser.snapshot)
}

func (browser *providerBrowser) resize(width, height int) {
	browser.table.Resize(max(0, width-frameBorderCells), max(0, height-frameBorderCells))
	browser.table.SetIndex(browser.table.Index(), &browser.snapshot)
}

func (snapshot *providerSnapshot) Len() int { return len(snapshot.entries) }
func (snapshot *providerSnapshot) Key(index int) string {
	return snapshot.entries[index].GetProviderInstanceId()
}

func (snapshot *providerSnapshot) Cells(index int, cells []string) {
	provider := snapshot.entries[index]
	cells[0] = providerText(provider.GetProviderFamily())
	cells[1] = providerText(provider.GetScope())
	cells[2] = providerReadLabel(provider.GetReadStatus())
	cells[3] = providerSupportLabel(provider.GetSupport())
}

// toggleProviders never refreshes inventory or follows the selected display family.
func (model *Model) toggleProviders() {
	if model.cancel != nil {
		model.cancel()
		model.cancel = nil
	}
	model.loading = false
	model.resetInspection()
	model.providers.stop()
	model.viewEpoch++
	model.providerView = !model.providerView
	model.details, model.diagnostics = false, false
	model.detailOffset = 0
}

func (model *Model) refreshProviders() tea.Cmd {
	if !model.active || !model.providerView || model.sdk == nil || model.ctx == nil {
		return nil
	}
	model.providers.stop()
	model.viewEpoch++
	model.providers.loading, model.providers.err = true, ""
	model.providers.errCode = v1.Code_OK
	ctx, cancel := context.WithTimeout(model.ctx, requestTimeout)
	model.providers.cancel = cancel
	sdk := model.sdk
	sessionEpoch, epoch, requestEpoch := model.sessionEpoch, model.viewEpoch, model.providers.requestEpoch
	return func() tea.Msg {
		defer cancel()
		result, err := readProviderSnapshot(ctx, sdk)
		return packageProvidersMsg{
			sessionEpoch: sessionEpoch, viewEpoch: epoch, requestEpoch: requestEpoch,
			result: result, err: err,
		}
	}
}

// readProviderSnapshot consumes exactly the SDK's bounded provider page.
func readProviderSnapshot(ctx context.Context, api packageProviderClient) (providerSnapshot, error) {
	batch, err := api.PackageProviders(ctx)
	if err != nil {
		return providerSnapshot{}, err
	}
	if contextErr := ctx.Err(); contextErr != nil {
		return providerSnapshot{}, contextErr
	}
	if batch == nil || batch.GetNextCursor() != "" || len(batch.GetRecords()) > maxProviderInstances {
		return providerSnapshot{}, errors.New("provider evidence exceeded one bounded page")
	}
	metadata := batch.GetMetadata()
	result := providerSnapshot{
		entries:  make([]*v1.PackageProvider, 0, len(batch.GetRecords())),
		received: true,
		complete: metadata.GetEnumerationComplete(),
		partial: metadata.GetPartial() || batch.GetLost() != 0 ||
			batch.GetSyncState() == v1.SyncState_PARTIAL || batch.GetSyncState() == v1.SyncState_GAP_DETECTED ||
			batch.GetSyncState() == v1.SyncState_SYNC_RESYNC_REQUIRED,
	}
	for _, record := range batch.GetRecords() {
		provider := record.GetPackageProvider()
		if provider.GetProviderInstanceId() == "" || record.GetId() != provider.GetProviderInstanceId() {
			return providerSnapshot{}, errors.New("provider evidence has no stable instance identity")
		}
		result.entries = append(result.entries, provider)
	}
	for _, limitation := range metadata.GetLimitations()[:min(len(metadata.GetLimitations()), maxLimitations)] {
		result.limitations = append(result.limitations, boundedSafe(limitation, maxMetadataBytes))
	}
	if len(metadata.GetLimitations()) > maxLimitations {
		result.limitations[maxLimitations-1] = "Additional discovery limitations omitted"
	}
	return result, nil
}

func (model *Model) acceptProviders(message *packageProvidersMsg) {
	if !model.active || !model.providerView || message.sessionEpoch != model.sessionEpoch ||
		message.viewEpoch != model.viewEpoch || message.requestEpoch != model.providers.requestEpoch {
		return
	}
	if model.providers.cancel != nil {
		model.providers.cancel()
		model.providers.cancel = nil
	}
	model.providers.loading = false
	if message.err != nil {
		model.providers.err = boundedSafe(message.err.Error(), maxMetadataBytes)
		if status, ok := errors.AsType[*client.Error](message.err); ok {
			model.providers.errCode = status.Code
		}
		return
	}
	model.providers.snapshot = message.result
	model.providers.table.Sync(&model.providers.snapshot)
	model.detailOffset = 0
}

func (model *Model) updateProviders(message tea.Msg) tea.Cmd {
	if key, ok := message.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "v", keyEscape:
			model.toggleProviders()
			return nil
		case "r":
			return model.refreshProviders()
		case "d":
			model.diagnostics = !model.diagnostics
			model.details = true
			model.detailOffset = 0
			return nil
		}
		if model.details {
			model.updateDetails(key.String())
			return nil
		}
		if key.String() == keyEnter {
			model.details = model.providers.snapshot.Len() != 0
			model.detailOffset = 0
			return nil
		}
	}
	if !model.details {
		model.providers.table.Update(message, &model.providers.snapshot)
	}
	return nil
}

func (model *Model) selectedProvider() *v1.PackageProvider {
	if model.providers.snapshot.Len() == 0 {
		return nil
	}
	return model.providers.snapshot.entries[model.providers.table.Index()]
}

var _ packageProviderClient = (*client.Client)(nil)
