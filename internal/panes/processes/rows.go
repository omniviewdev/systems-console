package processes

import (
	"math"
	"strconv"
	"strings"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	processColumns = 6
	maxTreeIndent  = 12
	maxFactBytes   = 1024
	percentPerCore = 100
)

type processRows struct {
	collapsed map[string]bool
	items     []TreeRow
	filtered  bool
}

func (rows *processRows) Len() int { return len(rows.items) }

func (rows *processRows) Key(index int) string { return rows.items[index].Key }

func (rows *processRows) Cells(index int, cells []string) {
	if len(cells) < processColumns {
		return
	}
	row := &rows.items[index]
	process := row.Record.GetProcess()
	cells[0] = strconv.FormatUint(uint64(process.GetRef().GetPid()), 10)
	cells[1] = rowFact(process.GetUserId())
	cells[2] = cpuText(process)
	cells[3] = optionalBytes(process.GetRssBytes(), process.RssBytes != nil)
	cells[4] = rowFact(process.GetState())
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
	cells[5] = indent + marker + rowFact(process.GetName()) + rowFlags(row)
}

func cpuText(process *v1.Process) string {
	value := process.GetCpuCores()
	if process.CpuCores == nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return "—"
	}
	// Percentage is per logical core; it is neither a subtree sum nor host-normalized CPU.
	return strconv.FormatFloat(value*percentPerCore, 'f', 1, 64) + "%"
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
		flags += " [orphan]"
	}
	if row.Cycle {
		flags += " [cycle]"
	}
	if !row.Qualified {
		flags += " [identity unavailable]"
	}
	if row.Context {
		flags += " [ancestor]"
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
