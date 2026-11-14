package ui_test

import (
	"math"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestPanelsContainWideTitlesAndStyledContent(t *testing.T) {
	t.Parallel()
	theme := ui.NewTheme(true, false)
	content := theme.Accent.Render(strings.Repeat("界", 1000)) + "\n" + strings.Repeat("row\n", 1000)
	for _, size := range [][2]int{{80, 21}, {120, 37}, {1, 4}, {8, 1}, {math.MaxInt, math.MaxInt}} {
		width, height := min(size[0], 512), min(size[1], 200)
		view := ui.Frame(theme, strings.Repeat("界", 1000), content, size[0], size[1])
		lines := strings.Split(view, "\n")
		if len(lines) != height {
			t.Fatalf("panel height escaped allocation: got %d, want %d", len(lines), height)
		}
		for _, line := range lines {
			if cells := ansi.StringWidth(line); cells != width {
				t.Fatalf("panel row escaped allocation: got %d cells, want %d", cells, width)
			}
		}
	}
}
