package files

import (
	"slices"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func (model *Model) key(event tea.KeyPressMsg) tea.Cmd {
	if model.editingFilter {
		return model.filterKey(event)
	}
	switch event.String() {
	case "enter":
		if model.picker {
			return model.enterRoot()
		}
		return model.enterSelected()
	case "backspace", "u":
		return model.parent()
	case "o":
		if model.picker {
			return nil
		}
		model.saveSelection()
		return model.showRoots(false)
	case "n":
		if !model.picker {
			return model.loadNext()
		}
	case "r":
		if model.picker {
			model.history, model.target = nil, nil
			model.historyIndex = -1
			return model.showRoots(true)
		}
		model.saveSelection()
		return model.startDirectory("Explicit restart at page 1; old cursor and pages released.")
	case "[", "alt+left":
		return model.historyMove(-1)
	case "]", "alt+right":
		return model.historyMove(1)
	case "/":
		if !model.picker {
			model.editingFilter, model.filterBefore = true, model.filter
		}
	case "esc":
		return model.escape()
	case "x":
		if model.preview != nil {
			model.previewHex, model.previewMode = !model.previewHex, true
			model.previewLine = 0
		}
	case ">":
		return model.shiftRange(1)
	case "<":
		return model.shiftRange(-1)
	case "ctrl+up", "ctrl+down", keyPreviewPageUp, "ctrl+pgdown":
		model.scrollPreview(event.String())
	default:
		return model.move(event)
	}
	return nil
}

func (model *Model) filterKey(event tea.KeyPressMsg) tea.Cmd {
	switch event.String() {
	case "enter":
		model.editingFilter = false
		return nil
	case "esc":
		model.editingFilter, model.filter = false, model.filterBefore
	case "ctrl+u":
		model.filter = ""
	case "backspace":
		_, size := utf8.DecodeLastRuneInString(model.filter)
		model.filter = model.filter[:len(model.filter)-size]
	default:
		if event.Text == "" || len(model.filter)+len(event.Text) > maxFilterBytes {
			return nil
		}
		model.filter += event.Text
	}
	model.restore = anchor{}
	model.rows.filter(model.filter)
	model.table.Sync(&model.rows)
	return model.inspectSelection()
}

func (model *Model) move(message tea.Msg) tea.Cmd {
	if !model.table.Update(message, model.currentRows()) || model.picker {
		return nil
	}
	model.restore = anchor{}
	return model.inspectSelection()
}

func (model *Model) escape() tea.Cmd {
	if model.preview != nil || model.previewBusy || model.previewErr != nil {
		model.clearPreview()
		model.status = "Preview cleared; Enter opens the selected regular file."
		model.layout()
		return nil
	}
	if !model.picker && model.filter != "" {
		model.filter = ""
		model.rows.filter("")
		model.table.Sync(&model.rows)
		return model.inspectSelection()
	}
	if model.picker && model.target != nil {
		return model.startDirectory("Returned from roots; explicitly restarted at page 1.")
	}
	return nil
}

func (model *Model) enterRoot() tea.Cmd {
	if model.roots.Len() == 0 {
		return nil
	}
	root := model.roots.roots[model.table.Index()]
	return model.navigate(location{root: root}, anchor{}, "Opened the selected explicit root at page 1.")
}

func (model *Model) parent() tea.Cmd {
	if model.target == nil {
		return nil
	}
	if model.picker {
		return model.startDirectory("Returned from roots; explicitly restarted at page 1.")
	}
	count := len(model.target.components)
	if count == 0 {
		model.saveSelection()
		return model.showRoots(false)
	}
	parent := location{
		root:       model.target.root,
		components: slices.Clone(model.target.components[:count-1]),
	}
	selection := anchor{native: model.target.components[count-1].native}
	return model.navigate(parent, selection, "Opened native parent at page 1; child selection restores only if loaded.")
}

func (model *Model) navigate(target location, selection anchor, status string) tea.Cmd {
	model.saveSelection()
	if model.target == nil || !sameLocation(model.target, &target) {
		if model.historyIndex+1 < len(model.history) {
			clear(model.history[model.historyIndex+1:])
			model.history = model.history[:model.historyIndex+1]
		}
		visit := historyEntry{target: target.clone(), selection: selection}
		if len(model.history) == historyTargets {
			copy(model.history, model.history[1:])
			model.history[len(model.history)-1] = visit
		} else {
			model.history = append(model.history, visit)
		}
		model.historyIndex = len(model.history) - 1
	}
	current := target.clone()
	model.target = &current
	return model.startDirectory(status)
}

func (model *Model) historyMove(delta int) tea.Cmd {
	index := model.historyIndex + delta
	if index < 0 || index >= len(model.history) {
		model.status = "No further native target in that history direction."
		return nil
	}
	model.saveSelection()
	model.historyIndex = index
	target := model.history[index].target.clone()
	model.target = &target
	return model.startDirectory("History restarts this target at page 1; no prior pages or cursors are retained.")
}

func (model *Model) saveSelection() {
	if model.picker || model.rows.Len() == 0 || model.historyIndex < 0 || model.historyIndex >= len(model.history) {
		return
	}
	row := model.rows.at(model.table.Index())
	model.history[model.historyIndex].selection = anchor{native: row.native, ordinal: row.ordinal}
}

func (model *Model) restoreSelection() {
	if model.restore.native == "" {
		return
	}
	fallback := -1
	for index := range model.rows.visible {
		row := model.rows.at(index)
		if row.native != model.restore.native {
			continue
		}
		if row.ordinal == model.restore.ordinal {
			model.table.SetIndex(index, &model.rows)
			model.restore = anchor{}
			return
		}
		if fallback < 0 {
			fallback = index
		}
	}
	if fallback >= 0 {
		model.table.SetIndex(fallback, &model.rows)
		model.restore = anchor{}
	}
}

func sameLocation(first, second *location) bool {
	firstRoot, secondRoot := first.root.GetReference(), second.root.GetReference()
	if firstRoot.GetId() != secondRoot.GetId() || firstRoot.GetGeneration() != secondRoot.GetGeneration() ||
		len(first.components) != len(second.components) {
		return false
	}
	for index := range first.components {
		if first.components[index].native != second.components[index].native {
			return false
		}
	}
	return true
}

func (model *Model) layout() {
	overhead := directoryFrameLines
	if model.height < expandedPaneHeight {
		overhead = compactFrameLines
	}
	height := model.height - overhead - model.previewHeight()
	if model.picker {
		height = model.height - rootFrameLines
	}
	model.table.Resize(model.width, max(0, height))
}

func (model *Model) previewHeight() int {
	if model.preview == nil && !model.previewBusy && model.previewErr == nil {
		return 0
	}
	return min(previewMaximumLines, max(previewMinimumLines, model.height/previewHeightDivisor))
}

func (model *Model) scrollPreview(key string) {
	if model.preview == nil {
		return
	}
	step := 1
	if key == keyPreviewPageUp || key == "ctrl+pgdown" {
		step = max(1, model.previewHeight()-previewHeaderLines)
	}
	if key == "ctrl+up" || key == keyPreviewPageUp {
		step = -step
	}
	model.previewLine = min(max(0, model.previewLine+step), max(0, model.previewLineCount()-1))
}

func (model *Model) selectedRow() *fileRow {
	if model.picker || model.rows.Len() == 0 {
		return nil
	}
	return model.rows.at(model.table.Index())
}

func (model *Model) resetTable(table *ui.Table) {
	model.table = table
	model.layout()
}
