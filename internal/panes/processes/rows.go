package processes

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	processColumns    = 5
	compactColumns    = 4
	narrowColumns     = 2
	compactTableWidth = 58
	narrowTableWidth  = 44
	maxTreeIndent     = 12
	maxFactBytes      = 1024
	percentPerCore    = 100
)

type processRows struct {
	collapsed map[string]bool
	items     []TreeRow
	columns   int
	filtered  bool
}

func newProcessTable(columns int) *ui.Table {
	pid := ui.Column{Title: padMetric("PID", pidColumnWidth), Width: pidColumnWidth}
	name := ui.Column{Title: "PROCESS"}
	cpu := ui.Column{Title: padMetric("CPU/core", cpuColumnWidth), Width: cpuColumnWidth}
	rss := ui.Column{Title: padMetric("RSS", rssColumnWidth), Width: rssColumnWidth}
	switch columns {
	case narrowColumns:
		return ui.NewTable(pid, name)
	case compactColumns:
		return ui.NewTable(pid, name, cpu, rss)
	default:
		return ui.NewTable(pid, name, ui.Column{Title: "STATE", Width: stateColumnWidth}, cpu, rss)
	}
}

func (rows *processRows) Len() int { return len(rows.items) }

func (rows *processRows) Key(index int) string { return rows.items[index].Key }

func (rows *processRows) Cells(index int, cells []string) {
	if len(cells) < narrowColumns {
		return
	}
	row := &rows.items[index]
	process := row.Record.GetProcess()
	cells[0] = padMetric(strconv.FormatUint(uint64(process.GetRef().GetPid()), 10), pidColumnWidth)
	marker := "  "
	if row.HasChildren {
		marker = "▾ "
		if !rows.filtered && rows.collapsed[row.Key] {
			marker = "▸ "
		}
	}
	indent := strings.Repeat("  ", min(row.Depth, maxTreeIndent))
	if row.Depth > maxTreeIndent {
		indent += "… "
	}
	cells[1] = indent + marker + rowFact(process.GetName()) + rowFlags(row)
	switch len(cells) {
	case compactColumns:
		cells[2] = padMetric(cpuText(process), cpuColumnWidth)
		cells[3] = padMetric(optionalBytes(process.GetRssBytes(), process.RssBytes != nil), rssColumnWidth)
	case processColumns:
		cells[2] = rowFact(process.GetState())
		cells[3] = padMetric(cpuText(process), cpuColumnWidth)
		cells[4] = padMetric(optionalBytes(process.GetRssBytes(), process.RssBytes != nil), rssColumnWidth)
	}
}

func padMetric(value string, width int) string {
	return strings.Repeat(" ", max(0, width-utf8.RuneCountInString(value))) + value
}

func cpuText(process *v1.Process) string {
	if process.CpuCores == nil {
		return "—"
	}
	// Percentage is per logical core; it is neither a subtree sum nor host-normalized CPU.
	value := process.GetCpuCores() * percentPerCore
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return "—"
	}
	return strconv.FormatFloat(value, 'f', 1, 64) + "%"
}

func optionalBytes(value uint64, present bool) string {
	if !present {
		return "—"
	}
	return ui.Bytes(value)
}

func knownText(value string) string {
	if value == "" {
		return "—"
	}
	return safeFact(value)
}

func safeFact(value string) string {
	if len(value) > maxFactBytes {
		return ui.Safe(value[:maxFactBytes]) + "… [truncated]"
	}
	return ui.Safe(value)
}

func rowFlags(row *TreeRow) string {
	var flags string
	if row.Orphan {
		flags += " [O]"
	}
	if row.Cycle {
		flags += " [C]"
	}
	if !row.Qualified {
		flags += " [?]"
	}
	if row.Context {
		flags += " [A]"
	}
	return flags
}

func rowFact(value string) string {
	if value == "" {
		return "—"
	}
	if len(value) > maxFactBytes {
		return value[:maxFactBytes] + "… [truncated]"
	}
	// ui.Table owns cell sanitization; pre-escaping here would corrupt backslashes.
	return value
}
