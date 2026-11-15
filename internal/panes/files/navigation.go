package files

import (
	"slices"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	helpGroupBrowse    = "Browse"
	helpGroupDirectory = "Directory"
	helpGroupInspect   = "Inspect"
)

func (model *Model) key(event tea.KeyPressMsg) tea.Cmd {
	if model.editingFilter {
		return model.filterKey(event)
	}
	switch event.String() {
	case "enter", "right", "l":
		if model.picker {
			return model.enterRoot()
		}
		return model.enterSelected()
	case "backspace", "left", "h", "u":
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
		return model.restartBrowsing()
	case "w":
		return model.toggleObservation()
	case "W":
		return model.toggleReconciliation()
	case "S":
		return model.toggleOrder()
	case "[", "alt+left":
		return model.historyMove(-1)
	case "]", "alt+right":
		return model.historyMove(1)
	case "/":
		if !model.picker {
			model.editingFilter, model.filterBefore = true, model.filter
			model.status = ""
		}
	case "esc":
		return model.escape()
	case "i", "d":
		model.showDetails = !model.showDetails
		model.status = ""
	case "x":
		model.togglePreviewFormat()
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

func (model *Model) togglePreviewFormat() {
	if model.preview != nil {
		model.previewHex, model.previewMode = !model.previewHex, true
		model.previewLine = 0
	}
}

func (model *Model) restartBrowsing() tea.Cmd {
	if model.picker {
		model.history, model.target = nil, nil
		model.historyIndex = -1
		return model.showRoots(true)
	}
	if model.live {
		if model.reconciliation == nil {
			model.status = reconciliationStoppedStatus
			return nil
		}
		return model.restartReconciliation()
	}
	model.saveSelection()
	return model.startDirectory("Refreshing directory")
}

func (model *Model) toggleOrder() tea.Cmd {
	if model.live {
		model.saveSelection()
		model.nativeOrder = true
		return model.startDirectory("Live off · Native order")
	}
	model.saveSelection()
	model.nativeOrder = !model.nativeOrder
	if model.picker {
		model.status = model.orderName() + " order · open a root to browse"
		return nil
	}
	return model.startDirectory("Switching to " + model.orderName() + " order")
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
	if !model.table.Update(message, model.currentRows()) {
		return nil
	}
	model.status = ""
	if model.picker {
		return nil
	}
	model.restore = anchor{}
	return model.inspectSelection()
}

func (model *Model) escape() tea.Cmd {
	if model.showDetails {
		model.showDetails = false
		model.status = ""
		return nil
	}
	if model.preview != nil || model.previewBusy || model.previewErr != nil {
		model.clearPreview()
		model.status = ""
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
		return model.startDirectory("Returning to directory")
	}
	return nil
}

func (model *Model) enterRoot() tea.Cmd {
	if model.roots.Len() == 0 {
		return nil
	}
	root := model.roots.roots[model.table.Index()]
	return model.navigate(location{root: root}, anchor{}, "Opening root")
}

func (model *Model) parent() tea.Cmd {
	if model.target == nil {
		return nil
	}
	if model.picker {
		return model.startDirectory("Returning to directory")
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
	return model.navigate(parent, selection, "Opening parent")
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
		model.status = "No further history"
		return nil
	}
	model.saveSelection()
	model.historyIndex = index
	target := model.history[index].target.clone()
	model.target = &target
	return model.startDirectory("Opening history")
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
	if first.root.GetNameEncoding() != second.root.GetNameEncoding() {
		return false
	}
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
	layout := model.dimensions()
	model.table.Resize(max(0, layout.listWidth-paneBorderLines), max(0, layout.listHeight-paneBorderLines))
	model.table.SetIndex(model.table.Index(), model.currentRows())
}

func (model *Model) previewHeight() int {
	if model.showDetails || model.preview == nil && !model.previewBusy && model.previewErr == nil {
		return 0
	}
	layout := model.dimensions()
	height := max(0, layout.detailHeight-paneBorderLines)
	if height < expandedSelectionHeight {
		return max(0, height-1)
	}
	return max(0, height-metadataSummaryLines-1)
}

func (model *Model) scrollPreview(key string) {
	if model.preview == nil {
		return
	}
	step := 1
	if key == keyPreviewPageUp || key == "ctrl+pgdown" {
		height := model.previewHeight()
		step = max(1, height-previewHeaderHeight(height))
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

// Help describes local keys only; the app renders it in its on-demand overlay.
func (*Model) Help() []pane.HelpBinding {
	return []pane.HelpBinding{
		{Keys: "↑ ↓ / j k", Action: "Select entry", Group: helpGroupBrowse},
		{Keys: "PgUp / PgDn", Action: "Page loaded names", Group: helpGroupBrowse},
		{Keys: "Enter / → / l", Action: "Open directory or preview file", Group: helpGroupBrowse},
		{Keys: "← / h / Backspace", Action: "Parent directory", Group: helpGroupBrowse},
		{Keys: "o", Action: "Choose granted root", Group: helpGroupBrowse},
		{Keys: "[ / ]", Action: "Back / forward history", Group: helpGroupBrowse},
		{
			Keys:   "S",
			Action: "Toggle global Name / streaming Native order; exit Live to Native",
			Group:  helpGroupDirectory,
		},
		{
			Keys:   "r",
			Action: "Refresh; keep cheap observation / restart active Live baseline",
			Group:  helpGroupDirectory,
		},
		{Keys: "w", Action: "Start / stop cheap directory observation", Group: helpGroupDirectory},
		{Keys: "W", Action: "Start / stop bounded Live names (512); required after STOPPED", Group: helpGroupDirectory},
		{Keys: "n", Action: "Load next page", Group: helpGroupDirectory},
		{Keys: "/", Action: "Filter loaded names only", Group: helpGroupDirectory},
		{Keys: "Esc", Action: "Clear filter / preview / return", Group: helpGroupDirectory},
		{Keys: "i / d", Action: "Item or root details", Group: helpGroupInspect},
		{Keys: "x", Action: "Toggle text / hex preview", Group: helpGroupInspect},
		{Keys: "< / >", Action: "Previous / next content range", Group: helpGroupInspect},
		{Keys: "Ctrl+↑ ↓ / Ctrl+PgUp PgDn", Action: "Scroll preview", Group: helpGroupInspect},
	}
}

func (model *Model) orderName() string {
	if model.nativeOrder {
		return "Native"
	}
	return "Name"
}
