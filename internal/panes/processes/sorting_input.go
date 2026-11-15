package processes

func (model *Model) sortProcesses(metric SortMetric, descending, flat bool) {
	selected := model.table.Selected()
	model.order = SortOrder{Metric: metric, Descending: descending, Flat: flat}
	model.projectRows(selected)
	model.selectionChanged(selected)
}

func (model *Model) diagnosticKey(key string) bool {
	switch key {
	case keyEscape, "d":
		model.escape()
	case "up", "k":
		model.scrollDetail(-1)
	case "down", "j":
		model.scrollDetail(1)
	case "pgup", "ctrl+u":
		model.scrollDetail(-max(1, model.detailHeight-1))
	case "pgdown", "ctrl+d":
		model.scrollDetail(max(1, model.detailHeight-1))
	case "home", "g":
		model.detailOffset = 0
	case "end", "G":
		model.scrollDetail(maxPaneHeight)
	default:
		return false
	}
	return true
}
