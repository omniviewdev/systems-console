package files

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
)

const staleSelectionStatus = "Selection stale · r refresh"

func (model *Model) inspectSelection() tea.Cmd {
	row := model.selectedRow()
	if model.selectionInspectionBlocked() {
		if row == nil || row.key != model.metadataKey {
			model.clearSelection()
			model.selectionStale = true
			model.layout()
		}
		return nil
	}
	if row == nil {
		model.clearSelection()
		model.layout()
		return nil
	}
	if row.key == model.metadataKey && !model.selectionStale {
		return nil
	}
	model.clearSelection()
	model.metadataKey = row.key
	model.layout()
	if !row.accessible {
		model.metadataErr = errors.New("name cannot be opened")
		return nil
	}
	target, valid := model.target.child(row)
	if !valid {
		model.metadataErr = errors.New("native path bound exceeded")
		return nil
	}
	model.selectCtx, model.selectCancel = context.WithCancel(model.viewCtx)
	stamp := model.nextEpoch()
	model.metadataID, model.metadataBusy = stamp.request, true
	api, ctx, key, request := model.api, model.selectCtx, row.key, target.wire()
	return func() tea.Msg {
		entry, err := api.FilesystemStat(ctx, request)
		return metadataMsg{epoch: stamp, key: key, entry: entry, err: err}
	}
}

func (model *Model) acceptMetadata(message *metadataMsg) tea.Cmd {
	if !model.validSelection(message.epoch, model.metadataID) || message.key != model.metadataKey {
		return nil
	}
	model.metadataBusy = false
	model.metadata, model.metadataErr = message.entry, message.err
	if message.err != nil || message.entry == nil {
		if model.metadataErr == nil {
			model.metadataErr = errors.New("filesystem stat returned no metadata")
		}
		model.openAfterStat = false
		return nil
	}
	if row := model.selectedRow(); !model.live && row != nil && row.key == message.key {
		metadata := message.entry.GetMetadata()
		row.kind = message.entry.GetType()
		row.size = metadata.GetSize()
		row.hasSize = metadata != nil && metadata.Size != nil
	}
	if model.openAfterStat {
		model.openAfterStat = false
		return model.openMetadata()
	}
	return nil
}

func (model *Model) enterSelected() tea.Cmd {
	if model.selectionInspectionBlocked() {
		return nil
	}
	row := model.selectedRow()
	if row == nil {
		return nil
	}
	if !row.accessible {
		model.status = "Name cannot be opened"
		return nil
	}
	if model.metadataBusy && model.metadataKey == row.key {
		model.openAfterStat = true
		model.status = "Inspecting…"
		return nil
	}
	model.metadataKey = ""
	command := model.inspectSelection()
	model.openAfterStat = model.metadataBusy
	return command
}

func (model *Model) openMetadata() tea.Cmd {
	row := model.selectedRow()
	if row == nil || model.metadata == nil {
		return nil
	}
	switch model.metadata.GetType() {
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_DIRECTORY:
		target, valid := model.target.child(row)
		if !valid {
			model.status = "Native path bound exceeded"
			return nil
		}
		return model.navigate(target, anchor{}, "Opening directory")
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE:
		return model.startPreview(0)
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_SYMLINK,
		v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REPARSE_POINT:
		model.status = "Link traversal disabled"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_OTHER:
		model.status = "Special file · no content preview"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_UNSPECIFIED:
		model.status = "Unknown file type"
	default:
		model.status = "Unsupported file type"
	}
	return nil
}

func (model *Model) startPreview(offset uint64) tea.Cmd {
	row := model.selectedRow()
	if row == nil || model.metadata == nil || model.metadata.GetType() !=
		v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE {
		return nil
	}
	if model.selectionStale || model.selectCtx == nil || model.selectCtx.Err() != nil ||
		model.live && !model.reconciliationCurrent(model.liveEpoch) {
		model.status = model.staleSelectionLabel()
		return nil
	}
	root := model.target.root
	if !root.GetContentReadAllowed() {
		model.status = "Read disabled for this root"
		return nil
	}
	if !root.GetContentReadSupported() {
		model.status = "Read unsupported · " + root.GetContentReadReason()
		return nil
	}
	bound := min(model.readBound, uint32(previewBytes))
	if bound == 0 {
		model.status = "Read disabled · no negotiated byte limit"
		return nil
	}
	if offset > math.MaxInt64-uint64(bound) {
		model.status = "Preview offset bound exceeded"
		return nil
	}
	target, valid := model.target.child(row)
	if !valid {
		model.status = "Native path bound exceeded"
		return nil
	}
	request := &v1.FilesystemReadRequest{
		Target: target.wire(), Offset: offset, Length: bound,
		ExpectedRevision: model.metadata.GetMetadata().GetRevision(),
	}
	owner, err := client.NewFilesystemPreview(model.sessionCtx, model.api, request)
	if err != nil {
		model.status = describeError(err)
		return nil
	}
	model.status = ""
	model.clearPreview()
	ctx, cancel := context.WithCancel(model.selectCtx)
	model.readCancel, model.readOwner = cancel, owner
	stamp := model.nextEpoch()
	model.readID, model.previewBusy = stamp.request, true
	key, work, sessionCtx := row.key, model.work, model.sessionCtx
	model.layout()
	return func() tea.Msg {
		fetchErr := fetchPreview(ctx, sessionCtx, work, owner)
		return previewMsg{epoch: stamp, key: key, owner: owner, err: fetchErr}
	}
}

func (model *Model) selectionInspectionBlocked() bool {
	if model.live {
		if model.liveEpoch != 0 && model.reconciliationCurrent(model.liveEpoch) &&
			model.viewCtx != nil && model.viewCtx.Err() == nil {
			return false
		}
		model.status = "Selection stale · await names / W restart"
		return true
	}
	if !model.knownChanged && model.viewCtx != nil && model.viewCtx.Err() == nil {
		return false
	}
	model.status = staleSelectionStatus
	return true
}

func (model *Model) acceptPreview(message *previewMsg) {
	if !model.validSelection(message.epoch, model.readID) || message.key != model.metadataKey ||
		message.owner != model.readOwner {
		message.owner.Abandon()
		return
	}
	model.previewBusy = false
	model.previewErr = message.err
	model.preview = message.owner.Take()
	model.readOwner = nil
	message.owner.Abandon()
	if message.err == nil && model.preview == nil {
		model.previewErr = errors.New("filesystem read returned no range")
	}
	if model.preview != nil && !model.previewMode {
		model.previewHex = !textLike(model.preview.Result().GetData())
	}
	model.layout()
}

func (model *Model) reconciliationCurrent(directory uint64) bool {
	return model.reconciliation != nil && model.reconciliation.current(directory)
}

func (model *Model) validSelection(stamp epoch, request uint64) bool {
	if !model.valid(stamp, request) {
		return false
	}
	if !model.live {
		return stamp.source == 0
	}
	return stamp.source == model.reconciliationEpoch && stamp.directory == model.liveEpoch &&
		model.reconciliationCurrent(stamp.directory)
}

func (model *Model) staleSelectionLabel() string {
	if model.live {
		return "Selection stale · Enter inspects"
	}
	return staleSelectionStatus
}

func (model *Model) shiftRange(direction int) tea.Cmd {
	if model.preview == nil || model.previewBusy {
		return nil
	}
	result := model.preview.Result()
	offset := result.GetOffset()
	bound := uint64(min(model.readBound, uint32(previewBytes)))
	switch {
	case direction > 0:
		if result.GetEof() {
			model.status = endOfDataLabel
			return nil
		}
		offset += uint64(len(result.GetData()))
	case offset > bound:
		offset -= bound
	default:
		offset = 0
	}
	return model.startPreview(offset)
}

func (model *Model) clearSelection() {
	if model.selectCancel != nil {
		model.selectCancel()
		model.selectCancel = nil
	}
	model.selectCtx = nil
	model.selectionStale = false
	model.metadata, model.metadataErr = nil, nil
	model.metadataKey = ""
	model.metadataID = 0
	model.metadataBusy, model.openAfterStat = false, false
	model.clearPreview()
	model.previewMode, model.previewHex = false, false
}

func (model *Model) clearPreview() {
	if model.readCancel != nil {
		model.readCancel()
		model.readCancel = nil
	}
	if model.readOwner != nil {
		model.readOwner.Abandon()
		model.readOwner = nil
	}
	model.preview.Close()
	model.preview, model.previewErr = nil, nil
	model.previewBusy = false
	model.readID = 0
	model.previewLine = 0
}

func describeError(err error) string {
	status, ok := errors.AsType[*client.Error](err)
	if !ok {
		return err.Error()
	}
	return statusLabel(status.Code) + ": " + status.Message
}

func statusLabel(code v1.Code) string {
	switch code {
	case v1.Code_UNSUPPORTED:
		return "unsupported"
	case v1.Code_POLICY_DENIED:
		return "policy denied"
	case v1.Code_PERMISSION_DENIED:
		return "permission denied"
	case v1.Code_RESOURCE_GONE, v1.Code_STALE_IDENTITY:
		return "stale"
	case v1.Code_OK, v1.Code_INVALID_ARGUMENT, v1.Code_NOT_FOUND, v1.Code_RESOURCE_EXHAUSTED,
		v1.Code_DEADLINE_EXCEEDED, v1.Code_CANCELLED, v1.Code_INTERNAL, v1.Code_TRANSPORT,
		v1.Code_DATA_GAP, v1.Code_RESYNC_REQUIRED, v1.Code_INCOMPATIBLE_VERSION:
		return strings.ToLower(strings.ReplaceAll(code.String(), "_", " "))
	default:
		return "unrecognized broker status " + strconv.FormatInt(int64(code), 10)
	}
}
