package packages

import (
	"context"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const maxInspectionLines = 512

type packageInspector interface {
	InspectPackage(context.Context, string) (*v1.Batch, error)
}

type packageInspection struct {
	cancel      context.CancelFunc
	native      *v1.InstalledPackage
	err         string
	key         string
	recordID    string
	limitations []string
	epoch       uint64
	loading     bool
	partial     bool
}

type packageInspectionResult struct {
	native      *v1.InstalledPackage
	limitations []string
	partial     bool
}

type packageInspectionMsg struct {
	err             error
	key             string
	recordID        string
	result          packageInspectionResult
	sessionEpoch    uint64
	inspectionEpoch uint64
	viewEpoch       viewEpoch
}

func (model *Model) selectedEntry() *packageEntry {
	if model.rows.Len() == 0 {
		return nil
	}
	return model.rows.entries[model.table.Index()]
}

func (model *Model) selectedInspection() *packageInspection {
	entry := model.selectedEntry()
	if entry == nil || model.inspection.key != entry.key || model.inspection.recordID != entry.recordID {
		return nil
	}
	return &model.inspection
}

func (model *Model) resetInspection() {
	if model.inspection.cancel != nil {
		model.inspection.cancel()
	}
	model.inspection = packageInspection{epoch: model.inspection.epoch + 1}
}

func (model *Model) syncInspectionSelection() {
	if model.inspection.key != "" && model.selectedInspection() == nil {
		model.resetInspection()
		model.detailOffset = 0
	}
}

func (model *Model) inspectSelected() tea.Cmd {
	if model.sdk == nil || model.ctx == nil || model.providerView {
		return nil
	}
	return model.inspectPackage(model.ctx, model.sdk)
}

// inspectPackage enriches only the explicitly opened selection, never inventory rows.
func (model *Model) inspectPackage(ctx context.Context, api packageInspector) tea.Cmd {
	entry := model.selectedEntry()
	if !model.active || model.providerView || entry == nil || entry.recordID == "" {
		return nil
	}
	if inspection := model.selectedInspection(); inspection != nil && (inspection.loading || inspection.native != nil) {
		return nil
	}
	model.resetInspection()
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	model.inspection.cancel = cancel
	model.inspection.key, model.inspection.recordID = entry.key, entry.recordID
	model.inspection.loading = true
	selected := *entry
	sessionEpoch, epoch, inspectionEpoch := model.sessionEpoch, model.viewEpoch, model.inspection.epoch
	return func() tea.Msg {
		defer cancel()
		result, err := readPackageInspection(ctx, api, &selected)
		return packageInspectionMsg{
			sessionEpoch: sessionEpoch, viewEpoch: epoch, inspectionEpoch: inspectionEpoch,
			key: selected.key, recordID: selected.recordID, result: result, err: err,
		}
	}
}

func readPackageInspection(
	ctx context.Context,
	api packageInspector,
	selected *packageEntry,
) (packageInspectionResult, error) {
	batch, err := api.InspectPackage(ctx, selected.recordID)
	if err != nil {
		return packageInspectionResult{}, err
	}
	if contextErr := ctx.Err(); contextErr != nil {
		return packageInspectionResult{}, contextErr
	}
	if len(batch.GetRecords()) != 1 || batch.GetNextCursor() != "" {
		return packageInspectionResult{}, errors.New("selected package inspection did not return one record")
	}
	record := batch.GetRecords()[0]
	native := record.GetInstalledPackage()
	if record.GetId() != selected.recordID || native == nil ||
		qualifiedKey(native.GetProvider(), native.GetScope(), native.GetNativeId()) != selected.key ||
		native.GetProviderInstanceId() != selected.native.GetProviderInstanceId() {
		return packageInspectionResult{}, errors.New("selected package identity changed; refresh native inventory")
	}
	metadata := batch.GetMetadata()
	result := packageInspectionResult{
		native: native,
		partial: metadata.GetPartial() || batch.GetLost() != 0 ||
			batch.GetSyncState() == v1.SyncState_PARTIAL || batch.GetSyncState() == v1.SyncState_GAP_DETECTED ||
			batch.GetSyncState() == v1.SyncState_SYNC_RESYNC_REQUIRED,
		limitations: make([]string, 0, min(len(metadata.GetLimitations()), maxLimitations)),
	}
	for _, limitation := range metadata.GetLimitations()[:min(len(metadata.GetLimitations()), maxLimitations)] {
		result.limitations = append(result.limitations, boundedSafe(limitation, maxMetadataBytes))
	}
	if len(metadata.GetLimitations()) > maxLimitations {
		result.limitations[maxLimitations-1] = "Additional selected metadata limits omitted"
	}
	return result, nil
}

func (model *Model) acceptInspection(message *packageInspectionMsg) {
	if !model.active || message.sessionEpoch != model.sessionEpoch || message.viewEpoch != model.viewEpoch ||
		message.inspectionEpoch != model.inspection.epoch || message.key != model.inspection.key ||
		message.recordID != model.inspection.recordID || model.selectedInspection() == nil {
		return
	}
	if model.inspection.cancel != nil {
		model.inspection.cancel()
		model.inspection.cancel = nil
	}
	model.inspection.loading = false
	if message.err != nil {
		model.inspection.err = boundedSafe(message.err.Error(), maxMetadataBytes)
		return
	}
	model.inspection.native = message.result.native
	model.inspection.partial = message.result.partial
	model.inspection.limitations = message.result.limitations
}

func (model *Model) appendInspectionStatus(lines []string) []string {
	inspection := model.selectedInspection()
	switch {
	case inspection == nil:
		return append(lines, "", ui.Description(model.theme, "Enter", "Inspect installed metadata"))
	case inspection.loading:
		return append(lines, "", ui.Description(model.theme, "Read", "Reading selected metadata…"))
	case inspection.err != "":
		return append(lines, "", ui.DescriptionDanger(model.theme, "Inspection", inspection.err),
			ui.Description(model.theme, "Retry", "Esc, then Enter"))
	default:
		if inspection.native.GetMetadata() == nil {
			lines = append(lines, "", ui.DescriptionWarning(model.theme, "Metadata", "not observed"))
		}
		if inspection.partial {
			lines = append(lines, ui.DescriptionWarning(model.theme, "Metadata", "Partial · d: limits"))
		}
		return lines
	}
}

func wrapInspectionLines(values []string, width int) []string {
	width = max(1, width)
	lines := make([]string, 0, min(len(values), maxInspectionLines))
	for _, value := range values {
		for line := range strings.SplitSeq(ansi.Hardwrap(value, width, true), "\n") {
			if len(lines) == maxInspectionLines-1 {
				return append(lines, ui.Clip("Additional detail text omitted", width))
			}
			lines = append(lines, ui.Clip(line, width))
		}
	}
	return lines
}

var _ packageInspector = (*client.Client)(nil)
