package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	tableHeaderLines = 2
	tableGap         = 2
	tableWheelStep   = 3
	maxTableColumns  = 12
	maxTableWidth    = 512
	maxTableHeight   = 200
)

// Column defines a title and preferred cell width. Zero width takes remaining space.
type Column struct {
	Title string
	Width int
	// Min is the least width of a flexible column (Width 0); other columns shrink first.
	Min int
	// Middle clips an over-long cell in the middle, so both its start and its end stay visible.
	Middle bool
}

// Rows exposes typed data without eagerly formatting every record.
// Cells fills the supplied scratch slice; it must not retain or resize it.
type Rows interface {
	Len() int
	Key(int) string
	Cells(int, []string)
}

// DangerRows is implemented by rows that can report a fault. The table draws such a row in the danger
// colour, also when it is selected, so a fault is visible in the list itself.
type DangerRows interface {
	Danger(index int) bool
}

// Table stores navigation, not the complete formatted dataset.
// Call Sync only when data changes; View formats visible rows only.
type Table struct {
	selected string
	columns  []Column
	widths   []int
	scratch  []string
	cursor   int
	offset   int
	width    int
	height   int
}

// NewTable creates a table with an owned, bounded column definition.
func NewTable(columns ...Column) *Table {
	if len(columns) > maxTableColumns {
		columns = columns[:maxTableColumns]
	}
	owned := append([]Column(nil), columns...)
	for index := range owned {
		owned[index].Width = min(max(0, owned[index].Width), maxTableWidth)
	}
	return &Table{columns: owned, widths: make([]int, len(owned)), scratch: make([]string, len(owned))}
}

// Resize changes the table allocation without touching the dataset.
func (table *Table) Resize(width, height int) {
	table.width = min(max(0, width), maxTableWidth)
	table.height = min(max(0, height), maxTableHeight)
	available := max(0, table.width-max(0, len(table.columns)-1)*tableGap)
	fixed, flexible, reserved := 0, 0, 0
	for _, column := range table.columns {
		if column.Width == 0 {
			flexible++
			reserved += max(1, column.Min)
		} else {
			fixed += max(1, column.Width)
		}
	}
	// Fixed columns give way before a flexible column falls below its minimum.
	space := max(0, available-reserved)
	for index, column := range table.columns {
		switch {
		case column.Width == 0 && fixed+reserved > available:
			table.widths[index] = max(1, min(max(1, column.Min), available))
		case column.Width == 0:
			table.widths[index] = max(1, max(column.Min, (available-fixed)/max(1, flexible)))
		case fixed+reserved > available:
			table.widths[index] = max(1, max(1, column.Width)*space/max(1, fixed))
		default:
			table.widths[index] = max(1, column.Width)
		}
	}
}

// Sync preserves selection by resource identity after a dataset replacement.
func (table *Table) Sync(rows Rows) {
	if rows.Len() == 0 {
		table.cursor, table.offset, table.selected = 0, 0, ""
		return
	}
	cursor := min(table.cursor, rows.Len()-1)
	if table.selected != "" {
		for index := range rows.Len() {
			if rows.Key(index) == table.selected {
				cursor = index
				break
			}
		}
	}
	table.SetIndex(cursor, rows)
}

// SetIndex selects a bounded row and scrolls only enough to make it visible.
func (table *Table) SetIndex(index int, rows Rows) {
	if rows.Len() == 0 {
		table.cursor, table.offset, table.selected = 0, 0, ""
		return
	}
	table.cursor = min(max(0, index), rows.Len()-1)
	table.selected = rows.Key(table.cursor)
	visible := max(1, table.height-tableHeaderLines)
	table.offset = min(max(0, table.offset), max(0, rows.Len()-visible))
	table.offset = min(table.cursor, table.offset)
	if table.cursor >= table.offset+visible {
		table.offset = table.cursor - visible + 1
	}
}

// Index returns the current data index; callers must check Rows.Len first.
func (table *Table) Index() int { return table.cursor }

// Selected returns the selected resource identity, not a changing row number.
func (table *Table) Selected() string { return table.selected }

// Update handles common keyboard and mouse-wheel navigation.
func (table *Table) Update(message tea.Msg, rows Rows) bool {
	position := table.cursor
	switch event := message.(type) {
	case tea.KeyPressMsg:
		switch event.String() {
		case "up", "k":
			position--
		case "down", "j":
			position++
		case "pgup", "ctrl+u":
			position -= max(1, table.height-tableHeaderLines)
		case "pgdown", "ctrl+d":
			position += max(1, table.height-tableHeaderLines)
		case "home", "g":
			position = 0
		case "end", "G":
			position = rows.Len() - 1
		default:
			return false
		}
	case tea.MouseWheelMsg:
		switch event.Button {
		case tea.MouseWheelUp:
			position -= tableWheelStep
		case tea.MouseWheelDown:
			position += tableWheelStep
		case ansi.MouseNone, ansi.MouseLeft, ansi.MouseMiddle, ansi.MouseRight,
			ansi.MouseWheelLeft, ansi.MouseWheelRight, ansi.MouseBackward, ansi.MouseForward,
			ansi.MouseButton10, ansi.MouseButton11:
			return false
		default:
			return false
		}
	default:
		return false
	}
	table.SetIndex(position, rows)
	return true
}

// View renders a bounded header and visible rows with terminal-safe cells.
func (table *Table) View(theme *Theme, rows Rows) string {
	if table.width <= 0 || table.height <= 0 || len(table.columns) == 0 {
		return ""
	}
	var out strings.Builder
	out.Grow(table.width * table.height)
	for index, column := range table.columns {
		table.scratch[index] = column.Title
	}
	out.WriteString(theme.Heading.Render(table.line()))
	if table.height == 1 {
		return out.String()
	}
	out.WriteByte('\n')
	out.WriteString(theme.Dim.Render(strings.Repeat("─", table.width)))
	end := min(rows.Len(), table.offset+max(0, table.height-tableHeaderLines))
	marked, canMark := rows.(DangerRows)
	for index := table.offset; index < end; index++ {
		for cell := range table.scratch {
			table.scratch[cell] = ""
		}
		rows.Cells(index, table.scratch)
		line := table.line()
		out.WriteByte('\n')
		danger := canMark && marked.Danger(index)
		switch {
		case index == table.cursor && danger:
			out.WriteString(theme.Selected.Foreground(theme.Danger.GetForeground()).Render(line))
		case index == table.cursor:
			out.WriteString(theme.Selected.Render(line))
		case danger:
			out.WriteString(theme.Danger.Render(line))
		default:
			out.WriteString(theme.Text.Render(line))
		}
	}
	return out.String()
}

func (table *Table) line() string {
	var out strings.Builder
	out.Grow(table.width)
	for index, value := range table.scratch {
		if index != 0 {
			out.WriteString("  ")
		}
		cell := Safe(value)
		if table.columns[index].Middle {
			cell = ClipMiddle(cell, table.widths[index])
		} else {
			cell = Clip(cell, table.widths[index])
		}
		out.WriteString(cell)
		out.WriteString(strings.Repeat(" ", max(0, table.widths[index]-ansi.StringWidth(cell))))
	}
	return Clip(out.String(), table.width)
}
