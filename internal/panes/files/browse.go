package files

import (
	"errors"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

func (model *Model) showRoots(discover bool) tea.Cmd {
	cleanup := sequence(model.resetReconciliation(), sequence(model.resetObservation(), model.stopView()))
	model.picker = true
	model.rows = directoryRows{}
	model.cachedDirectory = false
	model.filter, model.filterBefore = "", ""
	model.editingFilter = false
	model.loading, model.restart = discover, false
	model.beginView()
	model.status = ""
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
	model.status = "Loading roots…"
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
		model.status = describeError(message.err)
		return
	}
	model.roots.roots = message.result.GetRoots()
	model.pageLimit = min(uint32(pageEntries), message.result.GetMaxPageEntries())
	model.readBound = min(uint32(previewBytes), message.result.GetMaxReadBytes())
	model.observationLimit = message.result.GetMaxObservations()
	model.observationPathLimit = message.result.GetMaxObservationPathComponents()
	model.liveEntryLimit = min(uint32(retainedRows), message.result.GetMaxReconciliationEntries())
	model.liveStateLimit = min(uint32(reconciliationStateBytes), message.result.GetMaxReconciliationStateBytes())
	model.table.Sync(&model.roots)
	if model.roots.Len() == 0 {
		model.status = "No roots granted"
	} else {
		model.status = ""
	}
}

func (model *Model) startDirectory(status string) tea.Cmd {
	var observationCleanup tea.Cmd
	wasLive := model.live
	liveCleanup := model.resetReconciliation()
	if wasLive {
		model.knownChanged = false
	}
	if model.observationTarget != nil && !sameLocation(model.observationTarget, model.target) {
		observationCleanup = model.resetObservation()
	}
	cleanup := sequence(liveCleanup, sequence(observationCleanup, model.stopView()))
	if model.observation != nil {
		model.refresh = model.observation.checkpoint()
	}
	model.picker = false
	model.rows = directoryRows{encoding: model.target.root.GetNameEncoding()}
	model.cachedDirectory = false
	model.filter, model.filterBefore = "", ""
	model.editingFilter = false
	model.pageNumber, model.observed = 0, 0
	model.indexTotal, model.indexBytes = 0, 0
	model.loading, model.eof, model.restart = false, false, false
	model.restore = anchor{}
	if model.historyIndex >= 0 && model.historyIndex < len(model.history) {
		model.restore = model.history[model.historyIndex].selection
	}
	model.status = status
	model.beginView()
	model.resetTable(fileTable())
	request := &v1.FilesystemListRequest{Target: model.target.wire(), Limit: model.pageLimit}
	constructor := newNameCursorOwner
	if model.nativeOrder {
		constructor = newCursorOwner
	}
	owner, err := constructor(model.sessionCtx, model.api, request, model.work)
	if err != nil {
		model.restart = true
		model.status = describeError(err)
		return cleanup
	}
	model.owner = owner
	return sequence(cleanup, model.loadNext())
}

func (model *Model) loadNext() tea.Cmd {
	if model.live {
		model.status = "Live names bounded to 512 · S Native"
		return nil
	}
	if model.knownChanged && model.restart {
		model.status = "CHANGED · r refresh"
		return nil
	}
	if model.loading || model.picker || model.target == nil {
		return nil
	}
	if model.restart || model.owner == nil {
		model.status = "Iterator unavailable"
		return nil
	}
	if model.eof {
		model.status = endOfDataLabel
		return nil
	}
	stamp := model.nextEpoch()
	model.listID, model.loading = stamp.request, true
	owner, ctx := model.owner, model.viewCtx
	return func() tea.Msg {
		page, err := owner.fetch(ctx)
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
		model.status = describeError(message.err)
		if !model.nativeOrder {
			model.status = "S Native · " + model.status
		}
		return message.owner.shutdown(message.epoch.session)
	}
	model.pageNumber++
	if !model.rows.add(message.page.entries, model.pageNumber, model.observed, model.filter) {
		model.restart = true
		model.status = "Directory page exceeds retention bound"
		return message.owner.shutdown(message.epoch.session)
	}
	model.observed += uint64(len(message.page.entries))
	model.eof = message.page.eof
	model.indexTotal, model.indexBytes = message.page.total, message.page.indexBytes
	model.table.Sync(&model.rows)
	model.restoreSelection()
	model.status = ""
	if model.restore.native != "" {
		model.status = "Previous selection not loaded"
	}
	if model.pageNumber == 1 && model.refresh.valid {
		refresh := model.refresh
		model.refresh = observationRefresh{}
		if refresh.owner != model.observation || !refresh.owner.unchanged(refresh.checkpoint) {
			return model.invalidateDirectory()
		}
		model.knownChanged, model.selectionStale = false, false
	}
	return model.inspectSelection()
}
