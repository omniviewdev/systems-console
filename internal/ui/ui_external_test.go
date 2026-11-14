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
