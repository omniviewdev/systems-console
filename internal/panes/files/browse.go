package files

import (
	"errors"
	"strconv"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

func (model *Model) showRoots(discover bool) tea.Cmd {
	cleanup := model.stopView()
	model.picker = true
	model.rows = directoryRows{}
	model.filter, model.filterBefore = "", ""
	model.editingFilter = false
	model.loading, model.restart = discover, false
	model.beginView()
	model.status = "Choose an explicitly granted root. Native paths are not disclosed or inferred."
	if !discover {
		model.resetTable(rootTable())
		if model.target != nil {
			for index, root := range model.roots.roots {
				if root.GetReference().GetId() == model.target.root.GetReference().GetId() {
					model.table.SetIndex(index, &model.roots)
					break
				}
			}
		}
		return cleanup
	}
	model.roots = rootRows{}
	model.status = "Discovering explicit filesystem grants and effective bounds…"
	model.resetTable(rootTable())
	stamp := model.nextEpoch()
	model.rootsID = stamp.request
	api, ctx := model.api, model.viewCtx
	command := func() tea.Msg {
		result, err := api.FilesystemRoots(ctx)
		return rootsMsg{epoch: stamp, result: result, err: err}
	}
	return sequence(cleanup, command)
}

func (model *Model) acceptRoots(message *rootsMsg) {
	if !model.valid(message.epoch, model.rootsID) || !model.picker {
		return
	}
	model.loading = false
	if message.err != nil || message.result == nil {
		model.restart = true
		if message.err == nil {
			message.err = errors.New("filesystem roots returned no result")
		}
		model.status = describeError(message.err) + "; r retries root discovery explicitly."
		return
	}
	model.roots.roots = message.result.GetRoots()
	model.pageLimit = min(uint32(pageEntries), message.result.GetMaxPageEntries())
	model.readBound = min(uint32(previewBytes), message.result.GetMaxReadBytes())
	model.table.Sync(&model.roots)
	if model.roots.Len() == 0 {
		model.status = "No roots granted. Configure explicit filesystem roots on this server; SSH grants none."
	} else {
		model.status = "Choose a granted root; content reads require a separate grant. No symlink traversal."
	}
}

func (model *Model) startDirectory(status string) tea.Cmd {
	cleanup := model.stopView()
	model.picker = false
	model.rows = directoryRows{}
	model.filter, model.filterBefore = "", ""
	model.editingFilter = false
	model.pageNumber, model.observed = 0, 0
	model.loading, model.eof, model.restart = false, false, false
	model.restore = anchor{}
	if model.historyIndex >= 0 && model.historyIndex < len(model.history) {
		model.restore = model.history[model.historyIndex].selection
	}
	model.status = status
	model.beginView()
	model.owner = newCursorOwner(model.sessionCtx, model.api, model.target.root.GetReference(), model.work)
	model.resetTable(fileTable())
	return sequence(cleanup, model.loadNext())
}

func (model *Model) loadNext() tea.Cmd {
	if model.loading || model.picker || model.target == nil {
		return nil
	}
	if model.restart || model.owner == nil {
		model.status = "Iterator cannot continue; r explicitly restarts at page 1. No automatic replay."
		return nil
	}
	if model.eof {
		model.status = "Native iterator reached EOF; r explicitly starts a new observation. EOF is not a snapshot."
		return nil
	}
	stamp := model.nextEpoch()
	model.listID, model.loading = stamp.request, true
	owner, ctx := model.owner, model.viewCtx
	request := &v1.FilesystemListRequest{Target: model.target.wire(), Limit: model.pageLimit}
	return func() tea.Msg {
		page, err := owner.fetch(ctx, request)
		return pageMsg{epoch: stamp, owner: owner, page: page, err: err}
	}
}

func (model *Model) acceptPage(message *pageMsg) tea.Cmd {
	if !model.valid(message.epoch, model.listID) || message.owner != model.owner || model.picker {
		return message.owner.shutdown(message.epoch.session)
	}
	model.loading = false
	if message.err != nil {
		model.restart = true
		model.status = describeError(message.err) + "; r explicitly restarts at page 1."
		return message.owner.shutdown(message.epoch.session)
	}
	model.pageNumber++
	if !model.rows.add(message.page.entries, model.pageNumber, model.observed, model.filter) {
		model.restart = true
		model.status = "Directory page exceeds the 128-row/1 MiB retention bound; r explicitly restarts."
		return message.owner.shutdown(message.epoch.session)
	}
	model.observed += uint64(len(message.page.entries))
	model.eof = message.page.eof
	model.table.Sync(&model.rows)
	model.restoreSelection()
	if model.pageNumber == 1 {
		model.status += " Native-order page 1 loaded."
	} else {
		model.status = "Page " + strconv.FormatUint(
			model.pageNumber,
			10,
		) + " loaded in native order; metadata is selected-only."
	}
	if model.rows.evicted {
		model.status = "Older pages evicted. Only the newest four pages remain; r explicitly restarts at page 1."
	}
	if model.restore.native != "" {
		model.status = "Restarted at page 1; prior selection is not loaded. n loads forward; no automatic replay."
	}
	return model.inspectSelection()
}
