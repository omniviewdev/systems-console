package processes

import (
	"context"

	tea "charm.land/bubbletea/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

type inputMsg struct {
	message tea.Msg
	stamp   messageStamp
}

func wrapInputCommand(ctx context.Context, stamp messageStamp, command tea.Cmd) tea.Cmd {
	if command == nil {
		return nil
	}
	return func() tea.Msg {
		if ctx.Err() != nil {
			return nil
		}
		message := command()
		if ctx.Err() != nil || message == nil {
			return nil
		}
		if batch, ok := message.(tea.BatchMsg); ok {
			commands := make([]tea.Cmd, len(batch))
			for index, child := range batch {
				commands[index] = wrapInputCommand(ctx, stamp, child)
			}
			if combined := tea.Batch(commands...); combined != nil {
				return combined()
			}
			return nil
		}
		return inputMsg{stamp: stamp, message: message}
	}
}

func (model *Model) input(message tea.Msg) tea.Cmd {
	switch event := message.(type) {
	case tea.KeyPressMsg:
		if model.confirmation != nil {
			return model.confirmationKey(event)
		}
		if model.cgroup.editing {
			return model.cgroupKey(event)
		}
		if model.searching {
			return model.searchKey(event)
		}
		if model.diagnostics && model.diagnosticKey(event.String()) {
			return nil
		}
		if event.String() == "o" {
			model.startCgroupEdit()
			return nil
		}
		return model.processKey(event)
	case tea.PasteMsg:
		if model.CapturesInput() {
			return model.updateInput(event)
		}
	case tea.MouseWheelMsg:
		if !model.CapturesInput() && !model.diagnostics {
			previous := model.table.Selected()
			model.table.Update(event, &model.rows)
			model.selectionChanged(previous)
		}
	}
	return nil
}

func (model *Model) processKey(message tea.KeyPressMsg) tea.Cmd {
	switch message.String() {
	case "/":
		if model.search.Value() == "" {
			model.filterAnchor = model.table.Selected()
		}
		model.searching, model.inputStamp = true, model.nextStamp()
		return wrapInputCommand(model.viewContext, model.inputStamp, model.search.Focus())
	case keyEnter:
		return model.requestDetail()
	case "f":
		return model.requestInventory(v1.ProcessInventorySection_PROCESS_INVENTORY_SECTION_FILES, "open files")
	case "n":
		return model.requestInventory(v1.ProcessInventorySection_PROCESS_INVENTORY_SECTION_CONNECTIONS, "connections")
	case "h":
		return model.requestInventory(v1.ProcessInventorySection_PROCESS_INVENTORY_SECTION_THREADS, "threads")
	case "space":
		model.toggleCollapse()
	case "r":
		return model.refresh()
	case "c":
		model.sortProcesses(SortCPU, true, true)
	case "m":
		model.sortProcesses(SortMemory, true, true)
	case "p":
		model.sortProcesses(SortPID, false, false)
	case "N":
		model.sortProcesses(SortName, false, true)
	case "s":
		model.sortProcesses(model.order.Metric, !model.order.Descending, model.order.Flat)
	case "T":
		model.sortProcesses(model.order.Metric, model.order.Descending, !model.order.Flat)
	case "d":
		model.diagnostics = !model.diagnostics
		model.detailOffset = 0
		model.layout()
	case keyEscape:
		model.escape()
	case "[":
		model.scrollDetail(-1)
	case "]":
		model.scrollDetail(1)
	case "t":
		return model.confirmSignal(signalTerminate, "TERM")
	case "K":
		return model.confirmSignal(signalKill, "KILL")
	default:
		previous := model.table.Selected()
		model.table.Update(message, &model.rows)
		model.selectionChanged(previous)
	}
	return nil
}

func (model *Model) searchKey(message tea.KeyPressMsg) tea.Cmd {
	switch message.String() {
	case keyEscape:
		model.clearSearch()
		return nil
	case keyEnter:
		model.searching = false
		model.search.Blur()
		model.inputStamp = messageStamp{}
		return nil
	default:
		return model.updateInput(message)
	}
}

func (model *Model) updateInput(message tea.Msg) tea.Cmd {
	var command tea.Cmd
	if model.confirmation != nil {
		model.confirmInput, command = model.confirmInput.Update(message)
	} else if model.searching {
		previous, query := model.table.Selected(), model.search.Value()
		model.search, command = model.search.Update(message)
		if query != model.search.Value() {
			model.projectRows(previous)
			model.selectionChanged(previous)
		}
	}
	return wrapInputCommand(model.viewContext, model.inputStamp, command)
}

func (model *Model) toggleCollapse() {
	row := model.selectedRow()
	if model.order.Flat || row == nil || !row.HasChildren {
		return
	}
	key := row.Key
	if model.rows.collapsed[key] {
		delete(model.rows.collapsed, key)
	} else {
		model.rows.collapsed[key] = true
	}
	model.projectRows(key)
	if model.rows.filtered {
		model.notice = "Filtered ancestry · fold saved"
	}
}

func (model *Model) escape() {
	if model.diagnostics {
		model.diagnostics = false
		model.detailOffset = 0
		model.layout()
		return
	}
	if model.search.Value() != "" {
		model.clearSearch()
		return
	}
	if model.detailsOpen {
		model.detailsOpen = false
		model.clearDetail()
		model.layout()
	}
}

func (model *Model) clearSearch() {
	previous, preferred := model.table.Selected(), model.filterAnchor
	if preferred == "" {
		preferred = previous
	}
	model.search.Reset()
	model.search.Blur()
	model.searching, model.inputStamp = false, messageStamp{}
	model.projectRows(preferred)
	model.selectionChanged(previous)
	model.filterAnchor = ""
}
