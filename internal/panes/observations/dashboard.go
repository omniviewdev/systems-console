package observations

import (
	"math"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	dashboardRowDivisor       = 2
	dashboardColumnDivisor    = 2
	cpuSummaryLines           = 3
	cpuCoreMaximumRows        = 4
	cpuHistoryMinimumRows     = 3
	cpuPanelMaximumHeight     = cpuSummaryLines + cpuCoreMaximumRows + utilizationGraphMaximumHeight + panelBorderSize
	cpuGridMaximumColumns     = 2
	cpuGridMinimumColumnWidth = 30
	cpuCellLabelWidth         = 6
	cpuCellReservedWidth      = 14
	cpuCellGap                = "  "
	cpuCellGapWidth           = len(cpuCellGap)
	memorySummaryLines        = 5
	memoryPanelMaximumHeight  = memorySummaryLines + utilizationGraphMaximumHeight + panelBorderSize
	hostSummaryLines          = 5
	hostPanelHeight           = hostSummaryLines + panelBorderSize
	loadSummaryLines          = 4
	loadPanelHeight           = loadSummaryLines + panelBorderSize
	factsSplitMinimumHeight   = hostPanelHeight + loadPanelHeight
	loadPerCPUMinimumHeight   = loadSummaryLines
	unknownGaugeFraction      = -1.0
)

type cpuSummary struct {
	aggregate *v1.CPU
	value     string
	fraction  float64
	cores     int
}

type capacityUsage struct {
	fraction float64
	used     uint64
	valid    bool
}

func (model *Model) dashboard(width, height int) string {
	host := model.selected().record.GetHost()
	summary := model.summarizeCPU(host)
	cpuHeight := model.cpuPanelHeight(summary, width-panelBorderSize, height)
	lowerHeight := height - cpuHeight
	memoryWidth := width / dashboardColumnDivisor
	factsWidth := width - memoryWidth
	memoryHeight := min(lowerHeight, memoryPanelMaximumHeight)
	cpuTitle := model.cpuUtilization().title("CPU", width-panelBorderSize)
	if badges := model.badges(); badges != "" {
		cpuTitle += " · " + badges
	}
	cpu := ui.Frame(
		model.theme, cpuTitle,
		model.cpuDashboard(host, summary, width-panelBorderSize, cpuHeight-panelBorderSize),
		width, cpuHeight,
	)
	memory := ui.Frame(
		model.theme, model.memoryUtilization().title("Memory", memoryWidth-panelBorderSize),
		model.memoryDashboard(host, memoryWidth-panelBorderSize, memoryHeight-panelBorderSize),
		memoryWidth, memoryHeight,
	)
	facts := model.factsDashboard(host, factsWidth, lowerHeight)
	return lipgloss.JoinVertical(lipgloss.Left, cpu, lipgloss.JoinHorizontal(lipgloss.Top, memory, facts))
}

func (model *Model) cpuPanelHeight(cpu cpuSummary, width, height int) int {
	panelHeight := min(height/dashboardRowDivisor, cpuPanelMaximumHeight)
	if model.cpuUtilization().length() > 0 {
		return panelHeight
	}
	columns := max(1, min(cpuGridMaximumColumns, width/cpuGridMinimumColumnWidth))
	coreRows := min(cpuCoreMaximumRows, (cpu.cores+columns-1)/columns)
	contentRows := cpuSummaryLines + coreRows
	if cpu.fraction < 0 && (cpu.aggregate != nil || cpu.cores > 0) {
		contentRows++
	}
	return min(panelHeight, contentRows+panelBorderSize)
}

func (model *Model) factsDashboard(host *v1.Host, width, height int) string {
	inner := width - panelBorderSize
	if height < factsSplitMinimumHeight {
		content := model.hostDashboard(host, inner, hostSummaryLines) + "\n" +
			model.loadDashboard(host, inner, height-panelBorderSize-hostSummaryLines)
		return ui.Frame(model.theme, "Host · Load", content, width, height)
	}
	hostPanel := ui.Frame(model.theme, hostLabel,
		model.hostDashboard(host, inner, hostSummaryLines), width, hostPanelHeight)
	loadPanel := ui.Frame(model.theme, "Load",
		model.loadDashboard(host, inner, loadSummaryLines), width, loadPanelHeight)
	return fitArea(lipgloss.JoinVertical(lipgloss.Left, hostPanel, loadPanel), width, height)
}

func (model *Model) metricLine(metric, label, value string, width int) string {
	prefix := "  "
	selected := model.selected()
	if selected != nil && selected.metric == metric {
		prefix = "› "
	}
	line := ui.Clip(prefix+ui.Description(model.theme, label, value), width)
	if prefix == "› " {
		return model.theme.Selected.Render(line)
	}
	return line
}

func (model *Model) cpuDashboard(host *v1.Host, cpu cpuSummary, width, height int) string {
	meter := ui.NewResourceMeter(model.theme, ui.ResourceCPU)
	lines := make([]string, 0, max(0, height))
	lines = append(lines,
		model.metricLine("CPU busy", "Busy", cpu.value, width),
		meter.Render(cpu.fraction, width),
		model.metricLine("Logical CPUs", "Logical", reportedNumber(uint64(host.GetLogicalCpus())), width))
	if cpu.fraction < 0 && (cpu.aggregate != nil || cpu.cores > 0) {
		lines = append(lines, model.theme.Dim.Render(ui.Clip("Δ needs 2 valid samples", width)))
	}
	coreHeight := max(0, height-len(lines))
	if model.cpuUtilization().length() > 0 {
		coreHeight = max(0, coreHeight-cpuHistoryMinimumRows)
	}
	lines = model.appendCPUCoreRows(lines, host, cpu.cores, width, min(cpuCoreMaximumRows, coreHeight))
	if graph := model.cpuUtilization().render(model.theme, width, height-len(lines)); graph != "" {
		lines = append(lines, graph)
	}
	return strings.Join(lines, "\n")
}

func (model *Model) summarizeCPU(host *v1.Host) cpuSummary {
	summary := cpuSummary{fraction: unknownGaugeFraction, value: unreportedText}
	for _, cpu := range host.GetCpus() {
		if cpu == nil {
			continue
		}
		if cpu.GetIndex() == aggregateCPU {
			summary.aggregate = cpu
		} else {
			summary.cores++
		}
	}
	if rate, exists := model.cpuRates[aggregateCPU]; exists {
		summary.fraction = rate / percentScale
		summary.value = cpuRate(model.cpuRates, aggregateCPU)
	} else if summary.aggregate != nil {
		summary.value = samplingText
	}
	return summary
}

func (model *Model) appendCPUCoreRows(lines []string, host *v1.Host, coreCount, width, height int) []string {
	columns := max(1, min(cpuGridMaximumColumns, width/cpuGridMinimumColumnWidth))
	coreRows := max(0, height)
	if coreCount > coreRows*columns && coreRows > 0 {
		coreRows--
	}
	capacity := min(coreCount, coreRows*columns)
	cellWidth := max(1, (width-(columns-1)*cpuCellGapWidth)/columns)
	cells := model.cpuCoreCells(host, capacity, cellWidth)
	for index := 0; index < len(cells); index += columns {
		line := cells[index]
		if columns > 1 && index+1 < len(cells) {
			line = lipgloss.JoinHorizontal(lipgloss.Top, line, cpuCellGap, cells[index+1])
		}
		lines = append(lines, line)
	}
	if len(cells) < coreCount {
		lines = append(lines, model.theme.Dim.Render(ui.Clip(
			"Cores "+strconv.Itoa(len(cells))+" / "+strconv.Itoa(coreCount), width)))
	}
	return lines
}

func (model *Model) cpuCoreCells(host *v1.Host, capacity, width int) []string {
	cells := make([]string, 0, capacity)
	for _, cpu := range host.GetCpus() {
		if cpu == nil || cpu.GetIndex() == aggregateCPU {
			continue
		}
		if len(cells) >= capacity {
			break
		}
		cells = append(cells, model.cpuCoreCell(cpu, width))
	}
	return cells
}

func (model *Model) cpuCoreCell(cpu *v1.CPU, width int) string {
	meter := ui.NewResourceMeter(model.theme, ui.ResourceCPU)
	coreValue := "?"
	coreFraction := unknownGaugeFraction
	if rate, exists := model.cpuRates[cpu.GetIndex()]; exists {
		coreValue = strconv.FormatFloat(rate, 'f', 1, 64) + "%"
		coreFraction = rate / percentScale
	}
	label := "#" + number(uint64(cpu.GetIndex()))
	text := fitArea(label, cpuCellLabelWidth, 1) +
		meter.Render(coreFraction, max(0, width-cpuCellReservedWidth)) + " " + coreValue
	return fitArea(text, width, 1)
}

func (model *Model) memoryDashboard(host *v1.Host, width, height int) string {
	meter := ui.NewResourceMeter(model.theme, ui.ResourceMemory)
	usage := nativeUsage(host.GetMemoryTotalBytes(), host.GetMemoryAvailableBytes())
	usedValue := unknownText
	if usage.valid {
		usedValue = ui.Bytes(usage.used) + " · " + strconv.FormatFloat(usage.fraction*percentScale, 'f', 1, 64) + "%"
	}
	swapMetric := swapTotalLabel
	if row := model.selected(); row != nil && row.metric == swapFreeLabel {
		swapMetric = swapFreeLabel
	}
	lines := []string{
		model.metricLine("Memory used", "Used", usedValue, width),
		meter.Render(usage.fraction, width),
		model.metricLine("Memory total", "Total", reportedBytes(host.GetMemoryTotalBytes()), width),
		model.metricLine("Memory available", "Available", reportedBytes(host.GetMemoryAvailableBytes()), width),
		model.metricLine(swapMetric, "Swap", swapSummary(host), width),
	}
	if graph := model.memoryUtilization().render(model.theme, width, height-len(lines)); graph != "" {
		lines = append(lines, graph)
	}
	return strings.Join(lines, "\n")
}

func swapSummary(host *v1.Host) string {
	usage := nativeUsage(host.GetSwapTotalBytes(), host.GetSwapFreeBytes())
	if usage.valid {
		return ui.Bytes(usage.used) + " / " + ui.Bytes(host.GetSwapTotalBytes())
	}
	if host.GetSwapTotalBytes() > 0 {
		return unknownText + " / " + ui.Bytes(host.GetSwapTotalBytes())
	}
	return unknownText
}

func (model *Model) loadDashboard(host *v1.Host, width, height int) string {
	lines := []string{
		model.metricLine("Load 1m", "1m", optionalLoad(host, "load1"), width),
		model.metricLine("Load 5m", "5m", optionalLoad(host, "load5"), width),
		model.metricLine("Load 15m", "15m", optionalLoad(host, "load15"), width),
	}
	if height >= loadPerCPUMinimumHeight {
		perCPU := unknownText
		if host.Load1 != nil && host.GetLogicalCpus() > 0 {
			if value := host.GetLoad1(); value >= 0 && !math.IsNaN(value) && !math.IsInf(value, 0) {
				perCPU = strconv.FormatFloat(value/float64(host.GetLogicalCpus()), 'f', 2, 64)
			}
		}
		lines = append(lines, model.metricLine("", "1m / CPU", perCPU, width))
	}
	return strings.Join(lines, "\n")
}

func (model *Model) hostDashboard(host *v1.Host, width, height int) string {
	uptimeMetric := bootLabel
	if row := model.selected(); row != nil && row.metric == monotonicClockLabel {
		uptimeMetric = monotonicClockLabel
	}
	lines := []string{
		model.metricLine(hostLabel, hostLabel, known(host.GetHostname()), width),
		model.metricLine("Platform", "OS", known(host.GetOs())+" / "+known(host.GetArch()), width),
		model.metricLine("Kernel", "Kernel", known(host.GetKernel()), width),
		model.metricLine(
			uptimeMetric,
			"Uptime",
			hostUptime(host, model.metadata.GetMetadata().GetObservedUnixNano()),
			width,
		),
		model.metricLine(clockLabel, clockLabel, clockState(host, nil), width),
	}
	return strings.Join(lines[:min(len(lines), max(0, height))], "\n")
}

// Scalar zero has no presence in these native capacity fields. A zero
// denominator or free/available counter cannot produce a measured usage ratio.
func nativeUsage(total, available uint64) capacityUsage {
	if total == 0 || available == 0 || available > total {
		return capacityUsage{fraction: unknownGaugeFraction}
	}
	used := total - available
	return capacityUsage{fraction: float64(used) / float64(total), used: used, valid: true}
}

func (model *Model) mountSummary(width int) string {
	row := model.selected()
	if row == nil {
		return fitArea("", width, mountSummaryHeight)
	}
	mount := row.record.GetFilesystem()
	usage := nativeUsage(mount.GetTotalBytes(), mount.GetFreeBytes())
	value := unknownText + " / " + reportedBytes(mount.GetTotalBytes())
	if usage.valid {
		value = ui.Bytes(usage.used) + " / " + ui.Bytes(mount.GetTotalBytes()) + " · " +
			strconv.FormatFloat(usage.fraction*percentScale, 'f', 1, 64) + "%"
	}
	line := ui.DescriptionWarning(model.theme, "Used", value)
	if usage.valid {
		line = ui.Description(model.theme, "Used", value)
	}
	return ui.Clip(line, width) + "\n" + ui.Gauge(model.theme, usage.fraction, width)
}
