package processes

import (
	"math"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	maxResourceSamples      = 60
	parallelResourceWidth   = 110
	resourceColumnGap       = 2
	resourceCardCount       = 2
	resourceCardHeaderLines = 2
	resourceCardLabels      = 3
	resourceDeltaSamples    = 2
	resourceGraphCellBytes  = 3
)

const (
	cpuMetricLabel        = "CPU"
	cpuPercentMetricLabel = "CPU%"
	rssMetricLabel        = "RSS"
)

type resourceMetric uint8

const (
	resourceCPU resourceMetric = iota
	resourceRSS
)

// resourceSample retains numbers, not a process record or an optional-field pointer.
// A missing metric remains a gap even when the other metric is available.
type resourceSample struct {
	at         time.Time
	cpuPercent float64
	rssBytes   uint64
	cpuKnown   bool
	rssKnown   bool
}

// resourceHistory belongs only to the selected, verified process lifetime.
// Parent resets it when the session, view, or canonical source generation changes.
type resourceHistory struct {
	key      string
	source   string
	received time.Time
	values   [maxResourceSamples]resourceSample
	sequence uint64
	lost     uint64
	start    int
	count    int
}

type resourceFacts struct {
	axis   string
	footer string
	value  float64
	scale  float64
	known  bool
}

func (history *resourceHistory) sample(index int) *resourceSample {
	return &history.values[(history.start+index)%maxResourceSamples]
}

func (history *resourceHistory) append(sample resourceSample) {
	index := (history.start + history.count) % maxResourceSamples
	if history.count == maxResourceSamples {
		history.start = (history.start + 1) % maxResourceSamples
	} else {
		history.count++
	}
	history.values[index] = sample
}

// observeSelectedResources runs after a committed watch update or a selection change.
// Rendering, resizing, and scrolling never manufacture observations.
func (model *Model) observeSelectedResources() {
	row := model.selectedRow()
	if row == nil || !row.Qualified || !model.committed || !model.continuous ||
		model.loading || model.lastReceived.IsZero() {
		model.history = resourceHistory{}
		return
	}
	history := &model.history
	source := model.metadata.GetSource()
	if history.key != row.Key || history.source != source || history.lost != model.lost ||
		model.sequence < history.sequence || model.lastReceived.Before(history.received) ||
		!history.received.IsZero() && model.lastReceived.Sub(history.received) > sampleStaleAfter(model.intervalMS) {
		*history = resourceHistory{key: row.Key, source: source, lost: model.lost}
	}
	if history.count != 0 && history.sequence == model.sequence {
		return
	}
	process := row.Record.GetProcess()
	cpu, cpuKnown := selectedCPUPercent(process)
	history.append(resourceSample{
		at: model.lastReceived, cpuPercent: cpu, cpuKnown: cpuKnown,
		rssBytes: process.GetRssBytes(), rssKnown: process.RssBytes != nil,
	})
	history.sequence, history.received = model.sequence, model.lastReceived
}

func selectedCPUPercent(process *v1.Process) (float64, bool) {
	if process.CpuCores == nil {
		return 0, false
	}
	value := process.GetCpuCores() * percentPerCore
	if value < 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	return value, true
}

func (model *Model) selectedResourceLines(row *TreeRow) []string {
	width := max(0, model.detailWidth-panelBorderCells)
	height := max(0, model.detailHeight)
	process := row.Record.GetProcess()
	pid := ui.Description(model.theme, "PID", strconv.FormatUint(uint64(process.GetRef().GetPid()), 10))
	threads := ui.Description(model.theme, "Threads", threadText(process))
	state := model.theme.Accent.Render(processState(process.GetState()))
	state = ui.Clip(state, max(0, width-lipgloss.Width(pid)-statusColumnGap))
	identity := "verified"
	identityLine := ui.DescriptionSuccess
	if !row.Qualified {
		identity, identityLine = "unverified", ui.DescriptionWarning
	}
	switch {
	case row.Cycle:
		identity += " · cycle detached"
	case row.Orphan:
		identity += " · parent unlinked"
	case row.Context:
		identity += " · filter context"
	}
	parent := ""
	if row.ParentKey != "" {
		parent = "Parent " + strconv.FormatUint(uint64(process.GetParent().GetPid()), 10)
		if lipgloss.Width(threads)+statusColumnGap+len(parent) > width {
			parent = ""
		}
	}
	lines := []string{
		ui.Clip(model.theme.Heading.Render(knownText(process.GetName())), width),
		joinLine(pid, state, width),
		joinLine(threads, parent, width),
		ui.Clip(identityLine(model.theme, "Lifetime", identity), width),
	}
	if height <= len(lines) {
		return lines[:height]
	}
	history := &model.history
	if history.key != row.Key || history.source != model.metadata.GetSource() {
		history = nil
	}
	available := height - len(lines) - 1
	if width >= parallelResourceWidth && available >= resourceCardLabels+1 {
		leftWidth := (width - resourceColumnGap) / resourceCardCount
		rightWidth := width - resourceColumnGap - leftWidth
		cpu := model.resourceCard(process, history, resourceCPU, leftWidth, available)
		rss := model.resourceCard(process, history, resourceRSS, rightWidth, available)
		for index := range available {
			left := ui.Clip(cpu[index], leftWidth)
			lines = append(
				lines,
				left+strings.Repeat(" ", max(0, leftWidth-lipgloss.Width(left))+resourceColumnGap)+rss[index],
			)
		}
	} else {
		cpuHeight := available / resourceCardCount
		lines = append(lines, model.resourceCard(process, history, resourceCPU, width, cpuHeight)...)
		lines = append(lines, model.resourceCard(process, history, resourceRSS, width, available-cpuHeight)...)
	}
	caption := resourceHistoryCaption(history)
	if model.detailsOpen {
		detail := "Detail unavailable · d"
		switch {
		case model.cancelDetail != nil:
			detail = "Detail loading…"
		case len(model.detailLines) != 0:
			detail = "Detail ready · d"
		}
		caption = joinLine(caption, detail, width)
	}
	lines = append(lines, model.theme.Dim.Render(ui.Clip(caption, width)))
	return lines
}

func processState(value string) string {
	switch strings.ToUpper(value) {
	case "R":
		return "Running"
	case "S":
		return "Sleeping"
	case "I":
		return "Idle"
	case "D", "U":
		return "Waiting"
	case "T":
		return "Stopped"
	case "Z":
		return "Zombie"
	default:
		return knownText(value)
	}
}

func resourceHistoryCaption(history *resourceHistory) string {
	if history == nil || history.count == 0 {
		return "History — · selected samples only"
	}
	span := history.sample(history.count - 1).at.Sub(history.sample(0).at).Truncate(time.Second)
	return "History " + strconv.Itoa(history.count) + " · " + span.String() + " · · gap"
}

func (model *Model) resourceCard(
	process *v1.Process, history *resourceHistory, metric resourceMetric, width, height int,
) []string {
	width, height = min(max(width, 0), maxPaneWidth), min(max(height, 0), maxPaneHeight)
	if height == 0 {
		return nil
	}
	facts := resourceCardFacts(process, history, metric)
	label, valueText, kind := cpuMetricLabel, "—", ui.ResourceCPU
	if facts.known {
		valueText = strconv.FormatFloat(facts.value, 'f', 1, 64) + "%"
	}
	if metric == resourceRSS {
		label, valueText, kind = rssMetricLabel, optionalBytes(process.GetRssBytes(), facts.known), ui.ResourceMemory
		if delta := residentDelta(history); facts.known && delta != "—" {
			label += " Δ " + delta
		}
	}
	meter := ui.NewResourceMeter(model.theme, kind)
	lines := make([]string, 0, height)
	lines = append(lines, joinLine(model.theme.Accent.Render(label), model.theme.Heading.Render(valueText), width))
	if height == 1 {
		return lines
	}
	fraction := -1.0
	if facts.known {
		fraction = facts.value / facts.scale
	}
	lines = append(lines, meter.Render(fraction, width))
	if height > resourceCardLabels {
		graphHeight := height - resourceCardLabels
		graph := resourceGraph(history, metric, facts.scale, width, graphHeight)
		for row, line := range graph {
			lines = append(lines, meter.HistoryLine(line, row, graphHeight))
		}
	}
	if height > resourceCardHeaderLines {
		if metric == resourceCPU && width < lipgloss.Width(facts.axis)+statusColumnGap+len(facts.footer) {
			facts.footer = "100%=1 core"
			if width < lipgloss.Width(facts.axis)+statusColumnGap+len(facts.footer) {
				facts.footer = ""
			}
		}
		lines = append(lines, joinLine(model.theme.Dim.Render(facts.axis), model.theme.Dim.Render(facts.footer), width))
	}
	return lines
}

func resourceCardFacts(
	process *v1.Process, history *resourceHistory, metric resourceMetric,
) resourceFacts {
	cpu, cpuKnown := selectedCPUPercent(process)
	peakCPU, peakRSS := 0.0, process.GetRssBytes()
	anyCPU, anyRSS := cpuKnown, process.RssBytes != nil
	if cpuKnown {
		peakCPU = cpu
	}
	if history != nil {
		for index := range history.count {
			sample := history.sample(index)
			if sample.cpuKnown {
				peakCPU, anyCPU = max(peakCPU, sample.cpuPercent), true
			}
			if sample.rssKnown {
				peakRSS, anyRSS = max(peakRSS, sample.rssBytes), true
			}
		}
	}
	if metric == resourceCPU {
		facts := resourceFacts{
			value: cpu, known: cpuKnown,
			scale: max(percentPerCore, math.Ceil(peakCPU/percentPerCore)*percentPerCore),
			axis:  "unavailable", footer: "100%=1 logical core",
		}
		if math.IsInf(facts.scale, 0) {
			facts.scale = peakCPU
		}
		if anyCPU {
			facts.axis = "0–" + strconv.FormatFloat(facts.scale, 'f', 0, 64) + "%"
		}
		return facts
	}
	facts := resourceFacts{
		value: float64(process.GetRssBytes()), known: process.RssBytes != nil,
		scale: float64(max(uint64(1), peakRSS)), axis: "unavailable", footer: "selected peak",
	}
	if anyRSS {
		facts.axis = "0–" + ui.Bytes(peakRSS)
	}
	return facts
}

func residentDelta(history *resourceHistory) string {
	if history == nil || history.count < resourceDeltaSamples {
		return "—"
	}
	previous, current := history.sample(history.count-resourceDeltaSamples), history.sample(history.count-1)
	if !previous.rssKnown || !current.rssKnown {
		return "—"
	}
	switch {
	case current.rssBytes > previous.rssBytes:
		return "+" + ui.Bytes(current.rssBytes-previous.rssBytes)
	case current.rssBytes < previous.rssBytes:
		return "−" + ui.Bytes(previous.rssBytes-current.rssBytes)
	default:
		return ui.Bytes(0)
	}
}

// resourceGraph uses exactly one column per observed sample, newest at the right.
// Unobserved columns stay blank, missing values use ·, and measured zero uses ─.
// Values share the displayed numeric scale; neither interpolation nor a host total is used.
func resourceGraph(history *resourceHistory, metric resourceMetric, scale float64, width, height int) []string {
	width, height = min(max(width, 0), maxPaneWidth), min(max(height, 0), maxPaneHeight)
	lines := make([]string, height)
	count := 0
	if history != nil {
		count = min(history.count, width)
	}
	const blockLevels = 8
	for row := range height {
		var line strings.Builder
		line.Grow(width * resourceGraphCellBytes)
		line.WriteString(strings.Repeat(" ", width-count))
		for index := range count {
			sample := history.sample(history.count - count + index)
			value, known := sample.cpuPercent, sample.cpuKnown
			if metric == resourceRSS {
				value, known = float64(sample.rssBytes), sample.rssKnown
			}
			glyph := ' '
			switch {
			case !known && row == height-1:
				glyph = '·'
			case known && value == 0 && row == height-1:
				glyph = '─'
			case known && value > 0:
				filled := int(math.Ceil(min(value/scale, 1) * float64(height*blockLevels)))
				level := filled - (height-row-1)*blockLevels
				if level > 0 {
					glyph = '▁' + rune(min(level, blockLevels)-1)
				}
			}
			line.WriteRune(glyph)
		}
		lines[row] = line.String()
	}
	return lines
}
