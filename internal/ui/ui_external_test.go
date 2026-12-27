package ui_test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestRemoteTextCannotEmitTerminalOrBidiControls(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, input, want string }{
		{"ansi", "name\x1b[2J", `name\x1b[2J`},
		{"bidi", "safe\u202efile", `safe\u202efile`},
		{"invalid byte", "raw\xff", `raw\xff`},
		{"graphic names", `路径 "quoted" C:\logs`, `路径 "quoted" C:\logs`},
		{"replacement character", "valid �", "valid �"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := ui.Safe(test.input); got != test.want {
				t.Fatalf("unsafe or corrupted remote text: got %q, want %q", got, test.want)
			}
		})
	}
}

type countingRows struct {
	formatted []int
	count     int
}

func (rows *countingRows) Len() int             { return rows.count }
func (rows *countingRows) Key(index int) string { return strconv.Itoa(index) }
func (rows *countingRows) Cells(index int, cells []string) {
	rows.formatted = append(rows.formatted, index)
	cells[0] = "row " + strconv.Itoa(index)
}

func TestHugeTerminalAndDatasetFormatOnlyBoundedVisibleRows(t *testing.T) {
	t.Parallel()
	const records = 1_000_000
	rows := &countingRows{count: records}
	table := ui.NewTable(ui.Column{Title: "REMOTE DATA", Width: math.MaxInt})
	table.Resize(math.MaxInt, math.MaxInt)
	table.SetIndex(records-1, rows)
	view := table.View(ui.NewTheme(true, true), rows)
	const maxVisibleRows = 198
	if len(rows.formatted) == 0 || len(rows.formatted) > maxVisibleRows ||
		rows.formatted[len(rows.formatted)-1] != records-1 {
		t.Fatalf("render exceeded viewport or lost selected row: formatted=%d", len(rows.formatted))
	}
	const maxFrameBytes = 1 << 20
	if len(view) > maxFrameBytes || strings.Count(view, "\n") >= 200 {
		t.Fatal("terminal dimensions escaped frame bounds")
	}
	for index, record := range rows.formatted {
		if record != records-len(rows.formatted)+index {
			t.Fatal("render formatted records outside visible viewport")
		}
	}
}

func TestClipMiddleKeepsBothEnds(t *testing.T) {
	t.Parallel()
	if got := ui.ClipMiddle("abcdefghij", 6); got != "abc…ij" {
		t.Errorf("ClipMiddle = %q", got)
	}
	if got := ui.ClipMiddle("short", 10); got != "short" {
		t.Errorf("a fitting value changed: %q", got)
	}
	table := ui.NewTable(ui.Column{Title: "Name", Min: 12, Middle: true}, ui.Column{Title: "Value", Width: 30})
	table.Resize(30, 3) // fixed 30 + gap cannot fit: the name still keeps its minimum.
	rows := &namedRows{}
	view := table.View(ui.NewTheme(true, true), rows)
	if !strings.Contains(view, "…ing-7") {
		t.Errorf("the name lost its end:\n%s", view)
	}
}

type namedRows struct{}

func (*namedRows) Len() int                    { return 1 }
func (*namedRows) Key(int) string              { return "0" }
func (*namedRows) Cells(_ int, cells []string) { cells[0], cells[1] = "a-very-long-name-ending-7", "v" }

type faultRows struct{ countingRows }

func (*faultRows) Danger(index int) bool { return index%2 == 1 }

// A row that reports a fault is drawn in the danger colour, selected or not; other rows are not.
func TestDangerRowsUseTheDangerColour(t *testing.T) {
	t.Parallel()
	const danger = "255;133;148" // the dark theme's danger colour
	rows := &faultRows{countingRows{count: 4}}
	table := ui.NewTable(ui.Column{Title: "SLOT", Width: 0})
	table.Resize(20, 6)
	for _, selected := range []int{0, 1} {
		table.SetIndex(selected, rows)
		lines := strings.Split(table.View(ui.NewTheme(true, false), rows), "\n")[2:]
		for index, line := range lines {
			if got := strings.Contains(line, danger); got != (index%2 == 1) {
				t.Errorf("selected %d: row %d danger colour %v: %q", selected, index, got, line)
			}
		}
	}
}
