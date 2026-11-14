package files

import (
	"bytes"
	"context"
	"errors"
	"math"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
)

func (model *Model) inspectSelection() tea.Cmd {
	row := model.selectedRow()
	if row == nil {
		model.clearSelection()
		model.layout()
		return nil
	}
	if row.key == model.metadataKey {
		return nil
	}
	model.clearSelection()
	model.metadataKey = row.key
	model.layout()
	if !row.accessible {
		model.metadataErr = errors.New("native name is visible but lookup policy prohibits opening it")
		return nil
	}
	target, valid := model.target.child(row)
	if !valid {
		model.metadataErr = errors.New("native target exceeds the broker's 64-component/16 KiB path bound")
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
	if !model.valid(message.epoch, model.metadataID) || message.key != model.metadataKey {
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
	if model.openAfterStat {
		model.openAfterStat = false
		return model.openMetadata()
	}
	return nil
}

func (model *Model) enterSelected() tea.Cmd {
	row := model.selectedRow()
	if row == nil {
		return nil
	}
	if !row.accessible {
		model.status = "This native name cannot be opened; the enumerated name is preserved unchanged."
		return nil
	}
	if model.metadataBusy && model.metadataKey == row.key {
		model.openAfterStat = true
		model.status = "Inspecting selected native name before opening; links will not be followed."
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
			model.status = "Native target exceeds the broker's 64-component/16 KiB bound."
			return nil
		}
		return model.navigate(target, anchor{}, "Opened native directory at page 1; links are never followed.")
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE:
		return model.startPreview(0)
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_SYMLINK,
		v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REPARSE_POINT:
		model.status = "Link/reparse metadata only; traversal and content reads are intentionally prohibited."
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_OTHER:
		model.status = "Special-object metadata only; preview accepts regular files, not devices, sockets, or pipes."
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_UNSPECIFIED:
		model.status = "Native type is unknown; no traversal or content read attempted."
	default:
		model.status = "Unsupported native object type; no traversal or content read attempted."
	}
	return nil
}

func (model *Model) startPreview(offset uint64) tea.Cmd {
	row := model.selectedRow()
	if row == nil || model.metadata == nil || model.metadata.GetType() !=
		v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE {
		return nil
	}
	root := model.target.root
	if !root.GetContentReadAllowed() {
		model.status = "Content read denied by this root's separate grant; metadata browsing remains available."
		return nil
	}
	if !root.GetContentReadSupported() {
		model.status = "Content read unsupported by the native backend: " + root.GetContentReadReason()
		return nil
	}
	bound := min(model.readBound, uint32(previewBytes))
	if bound == 0 {
		model.status = "No positive content-read bound was negotiated; no preview requested."
		return nil
	}
	if offset > math.MaxInt64-uint64(bound) {
		model.status = "Preview range exceeds the native signed-offset bound."
		return nil
	}
	target, valid := model.target.child(row)
	if !valid {
		model.status = "Native preview target exceeds the broker's component/path bound."
		return nil
	}
	model.clearPreview()
	ctx, cancel := context.WithCancel(model.selectCtx)
	model.readCancel = cancel
	owner := newPreviewOwner(model.sessionCtx, model.api, model.work)
	model.readOwner = owner
	stamp := model.nextEpoch()
	model.readID, model.previewBusy = stamp.request, true
	request := &v1.FilesystemReadRequest{
		Target: target.wire(), Offset: offset, Length: bound,
		ExpectedRevision: bytes.Clone(model.metadata.GetMetadata().GetRevision()),
	}
	key := row.key
	model.layout()
	return func() tea.Msg {
		err := owner.fetch(ctx, request)
		return previewMsg{epoch: stamp, key: key, owner: owner, err: err}
	}
}

func (model *Model) acceptPreview(message *previewMsg) {
	if !model.valid(message.epoch, model.readID) || message.key != model.metadataKey ||
		message.owner != model.readOwner {
		message.owner.close()
		return
	}
	model.previewBusy = false
	model.previewErr = message.err
	model.preview = message.owner.result()
	if message.err == nil && model.preview == nil {
		model.previewErr = errors.New("filesystem read returned no range")
	}
	if model.preview != nil && !model.previewMode {
		model.previewHex = !textLike(model.preview.GetData())
	}
	model.layout()
}

func (model *Model) shiftRange(direction int) tea.Cmd {
	if model.preview == nil || model.previewBusy {
		return nil
	}
	offset := model.preview.GetOffset()
	bound := uint64(min(model.readBound, uint32(previewBytes)))
	switch {
	case direction > 0:
		if model.preview.GetEof() {
			model.status = "Preview observed EOF; Enter rereads from zero after fresh selection metadata."
			return nil
		}
		offset += uint64(len(model.preview.GetData()))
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
		model.readOwner.close()
		model.readOwner = nil
	}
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
		return "unsupported by this broker/platform"
	case v1.Code_POLICY_DENIED:
		return "denied by explicit broker policy"
	case v1.Code_PERMISSION_DENIED:
		return "denied by native permissions"
	case v1.Code_RESOURCE_GONE, v1.Code_STALE_IDENTITY:
		return "native object or cursor changed/expired"
	case v1.Code_OK, v1.Code_INVALID_ARGUMENT, v1.Code_NOT_FOUND, v1.Code_RESOURCE_EXHAUSTED,
		v1.Code_DEADLINE_EXCEEDED, v1.Code_CANCELLED, v1.Code_INTERNAL, v1.Code_TRANSPORT,
		v1.Code_DATA_GAP, v1.Code_RESYNC_REQUIRED, v1.Code_INCOMPATIBLE_VERSION:
		return strings.ToLower(strings.ReplaceAll(code.String(), "_", " "))
	default:
		return "unrecognized broker status " + strconv.FormatInt(int64(code), 10)
	}
}
