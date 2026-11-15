package observations

import (
	"math"
	"strconv"
	"strings"
	"time"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/pane"
	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	utilizationHistoryCapacity    = 120
	utilizationGraphMaximumHeight = 12
	utilizationGraphMinimumHeight = 2
	utilizationAxisWidth          = 5
)

type utilizationSample struct {
	fraction float64
	observed int64
}

type utilizationHistory struct {
	values [utilizationHistoryCapacity]utilizationSample
	start  int
	count  int
}

type utilizationSamples struct {
	cpu    utilizationHistory
	memory utilizationHistory
}

type utilizationWindow struct {
	firstObserved int64
	span          int64
	offset        int
	count         int
}

type utilizationPoint struct {
	x int
	y int
}

func (history *utilizationHistory) append(fraction float64, observed int64) {
	if history.count > 0 && utilizationClockChanged(history.at(history.count-1).observed, observed) {
		history.clear()
	}
	index := (history.start + history.count) % utilizationHistoryCapacity
	if history.count == utilizationHistoryCapacity {
		history.start = (history.start + 1) % utilizationHistoryCapacity
	} else {
		history.count++
	}
	history.values[index] = utilizationSample{fraction: fraction, observed: observed}
}

func utilizationClockChanged(before, after int64) bool {
	if before <= 0 || after <= 0 {
		return (before > 0) != (after > 0)
	}
	return after <= before
}

func (history *utilizationHistory) clear() {
	history.start, history.count = 0, 0
}

func (history *utilizationHistory) at(index int) utilizationSample {
	return history.values[(history.start+index)%utilizationHistoryCapacity]
}

func (history *utilizationHistory) length() int {
	if history == nil {
		return 0
	}
	return history.count
}

func (history *utilizationHistory) window(width int) utilizationWindow {
	visible := min(history.length(), max(0, width-utilizationAxisWidth))
	window := utilizationWindow{offset: history.length() - visible, count: visible}
	if visible > 1 {
		window.firstObserved = history.at(window.offset).observed
		latest := history.at(window.offset + visible - 1).observed
		if window.firstObserved > 0 && latest > window.firstObserved {
			window.span = latest - window.firstObserved
		}
	}
	return window
}

func (history *utilizationHistory) title(label string, width int) string {
	window := history.window(width)
	if window.count == 0 {
		return label
	}
	count := strconv.Itoa(window.count)
	if window.count < history.count {
		count += "/" + strconv.Itoa(history.count)
	}
	unit := " samples"
	if history.count == 1 {
		unit = " sample"
	}
	title := label + " · " + count + unit
	if window.span > 0 {
		title += " · " + time.Duration(window.span).Round(time.Second).String()
	} else if window.count > 1 {
		title += " · time ?"
	}
	return title
}

func (history *utilizationHistory) render(theme *ui.Theme, width, height int) string {
	width = min(max(0, width), maxWidth)
	height = min(max(0, height), utilizationGraphMaximumHeight)
	plotWidth := width - utilizationAxisWidth
	window := history.window(width)
	if window.count == 0 || height < utilizationGraphMinimumHeight {
		return ""
	}
	canvas := make([]rune, plotWidth*height)
	for index := range canvas {
		canvas[index] = ' '
	}
	history.draw(canvas, plotWidth, height, window)
	var out strings.Builder
	out.Grow(width * height)
	for row := range height {
		if row > 0 {
			out.WriteByte('\n')
		}
		axis := "     "
		switch row {
		case 0:
			axis = "100% "
		case height - 1:
			axis = "  0% "
		}
		out.WriteString(theme.Dim.Render(axis))
		out.WriteString(theme.Accent.Render(string(canvas[row*plotWidth : (row+1)*plotWidth])))
	}
	return out.String()
}

func (history *utilizationHistory) draw(canvas []rune, width, height int, window utilizationWindow) {
	previous := utilizationPoint{x: width - 1, y: utilizationRow(history.at(window.offset).fraction, height)}
	if window.count == 1 {
		canvas[previous.y*width+previous.x] = '●'
		return
	}
	previous.x = 0
	for index := 1; index < window.count; index++ {
		sample := history.at(window.offset + index)
		point := utilizationPoint{
			x: window.column(index, sample.observed, width),
			y: utilizationRow(sample.fraction, height),
		}
		drawUtilizationSegment(canvas, width, previous, point)
		previous = point
	}
}

func (window utilizationWindow) column(index int, observed int64, width int) int {
	if window.span > 0 {
		position := float64(observed-window.firstObserved) / float64(window.span)
		return int(math.Round(position * float64(width-1)))
	}
	return index * (width - 1) / (window.count - 1)
}

func utilizationRow(fraction float64, height int) int {
	return int(math.Round((1 - fraction) * float64(height-1)))
}

// Only consecutive measured points are connected. A lone sample remains a dot;
// the graph never fills time before the first sample or after the latest sample.
func drawUtilizationSegment(canvas []rune, width int, before, after utilizationPoint) {
	if before.x == after.x {
		drawUtilizationColumn(canvas, width, before.x, before.y, after.y)
	} else {
		previousRow := before.y
		for column := before.x + 1; column <= after.x; column++ {
			row := before.y + (after.y-before.y)*(column-before.x)/(after.x-before.x)
			drawUtilizationColumn(canvas, width, column, previousRow, row)
			canvas[row*width+column] = '━'
			previousRow = row
		}
	}
	canvas[before.y*width+before.x] = '●'
	canvas[after.y*width+after.x] = '●'
}

func drawUtilizationColumn(canvas []rune, width, column, before, after int) {
	for row := min(before, after); row <= max(before, after); row++ {
		canvas[row*width+column] = '│'
	}
}

func (model *Model) recordUtilization(host *v1.Host) {
	if model.destination != pane.Overview {
		return
	}
	rate, validCPU := model.cpuRates[aggregateCPU]
	usage := nativeUsage(host.GetMemoryTotalBytes(), host.GetMemoryAvailableBytes())
	if model.utilization == nil {
		if !validCPU && !usage.valid {
			return
		}
		model.utilization = new(utilizationSamples)
	}
	observed := model.metadata.GetMetadata().GetObservedUnixNano()
	if validCPU {
		model.utilization.cpu.append(rate/percentScale, observed)
	} else {
		model.utilization.cpu.clear()
	}
	if usage.valid {
		model.utilization.memory.append(usage.fraction, observed)
	} else {
		model.utilization.memory.clear()
	}
}

func (model *Model) resetUtilization() {
	model.previousHost = nil
	if model.utilization != nil {
		model.utilization.cpu.clear()
		model.utilization.memory.clear()
	}
}

func (model *Model) cpuUtilization() *utilizationHistory {
	if model.utilization == nil {
		return nil
	}
	return &model.utilization.cpu
}

func (model *Model) memoryUtilization() *utilizationHistory {
	if model.utilization == nil {
		return nil
	}
	return &model.utilization.memory
}
