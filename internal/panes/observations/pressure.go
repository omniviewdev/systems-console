package observations

import (
	"strconv"
	"strings"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	memoryPressureLabel  = "Memory pressure"
	memoryStallSomeLabel = "Memory stall some"
	memoryStallFullLabel = "Memory stall full"
	cpuPressureLabel     = "CPU pressure"
	swapInLabel          = "Swap in"
	swapOutLabel         = "Swap out"
	microsPerSecond      = 1e6
	percentPrecision     = 2
	stallPrecision       = 3
	notMeaningfulText    = "not reported (undefined or unavailable)"
	pressureLevelPrefix  = "MEMORY_PRESSURE_LEVEL_"
	pressureLineKinds    = 2
)

func pressureMetrics() []string {
	return append([]string{
		memoryPressureLabel, memoryStallSomeLabel, memoryStallFullLabel, cpuPressureLabel, swapInLabel, swapOutLabel,
	}, labels(psiMetrics())...)
}

// pressureMetric explains Linux PSI, macOS pressure level, and swap traffic. A nil
// optional or message means the broker did not report it; that is never a zero.
func pressureMetric(metric string, host *v1.Host) (metricValue, bool) {
	switch metric {
	case memoryPressureLabel:
		return metricValue{
			text:           memoryLevel(host),
			interpretation: "Native macOS pressure state; capacity and stall time are separate. Linux reports stall time.",
		}, true
	case memoryStallSomeLabel:
		return metricValue{
			text:           stallTime(host.MemorySomeStallUs != nil, host.GetMemorySomeStallUs()),
			interpretation: "Linux PSI cumulative time with at least one task stalled on memory; not a rate",
		}, true
	case memoryStallFullLabel:
		return metricValue{
			text:           stallTime(host.MemoryFullStallUs != nil, host.GetMemoryFullStallUs()),
			interpretation: "Linux PSI cumulative time with every non-idle task stalled on memory; not a rate",
		}, true
	case cpuPressureLabel:
		return metricValue{
			text:           pressureText(host.GetCpuPressure(), false),
			interpretation: "Linux PSI host CPU stall percentages and cumulative time; full is undefined for host CPU",
		}, true
	case swapInLabel:
		return metricValue{
			text:           cumulativeBytes(host.SwapInBytes != nil, host.GetSwapInBytes()),
			interpretation: "Cumulative bytes brought in from swap; not general page-ins and not a rate",
		}, true
	case swapOutLabel:
		return metricValue{
			text:           cumulativeBytes(host.SwapOutBytes != nil, host.GetSwapOutBytes()),
			interpretation: "Cumulative bytes sent to swap; not general page-outs and not a rate",
		}, true
	}
	return metricValue{}, false
}

func memoryLevel(host *v1.Host) string {
	if host.MemoryPressureLevel == nil {
		return absentText
	}
	level := host.GetMemoryPressureLevel()
	if level == v1.MemoryPressureLevel_MEMORY_PRESSURE_LEVEL_UNSPECIFIED {
		return unknownText
	}
	return strings.ToLower(strings.TrimPrefix(level.String(), pressureLevelPrefix))
}

// stallTime keeps a measured zero distinct from an absent counter.
func stallTime(present bool, microseconds uint64) string {
	if !present {
		return absentText
	}
	return strconv.FormatFloat(float64(microseconds)/microsPerSecond, 'f', stallPrecision, 64) + " s cumulative"
}

func cumulativeBytes(present bool, value uint64) string {
	if !present {
		return absentText
	}
	return ui.Bytes(value) + " cumulative"
}

// pressureText renders PSI. The full line is included only when the source defines it.
func pressureText(pressure *v1.Pressure, includeFull bool) string {
	if pressure == nil {
		return absentText
	}
	parts := make([]string, 0, pressureLineKinds)
	if some := pressure.GetSome(); some != nil {
		parts = append(parts, "some "+pressureLine(some))
	}
	if full := pressure.GetFull(); includeFull && full != nil {
		parts = append(parts, "full "+pressureLine(full))
	}
	if len(parts) == 0 {
		return notMeaningfulText
	}
	return strings.Join(parts, " · ")
}

func pressureLine(line *v1.PressureLine) string {
	return "10s " + percent(line.GetAvg10()) + " 60s " + percent(line.GetAvg60()) + " 300s " +
		percent(
			line.GetAvg300(),
		) + " Σ " + strconv.FormatFloat(float64(line.GetTotalUs())/microsPerSecond, 'f', 1, 64) + " s"
}

func percent(value float64) string {
	return strconv.FormatFloat(value, 'f', percentPrecision, 64) + "%"
}

// topologySummary describes counts without treating an unreported count as zero.
func topologySummary(topology *v1.CPUTopology) string {
	if topology == nil {
		return absentText
	}
	logical := optionalCount(topology.LogicalCpus != nil, uint64(topology.GetLogicalCpus()))
	cores := optionalCount(topology.PhysicalCores != nil, uint64(topology.GetPhysicalCores()))
	return logical + " logical · " + cores + " physical cores · " + number(uint64(len(topology.GetLanes()))) + " lanes"
}

func optionalCount(present bool, value uint64) string {
	if !present {
		return unknownText
	}
	return strconv.FormatUint(value, 10)
}

func optionalSigned(present bool, value int32) string {
	if !present {
		return unknownText
	}
	return strconv.FormatInt(int64(value), 10)
}

func performanceLevels(topology *v1.CPUTopology) string {
	if topology == nil {
		return absentText
	}
	levels := topology.GetPerformanceLevels()
	if len(levels) == 0 {
		return "none reported"
	}
	parts := make([]string, 0, len(levels))
	for _, level := range levels {
		parts = append(
			parts,
			known(level.GetName())+" "+optionalCount(level.LogicalCpus != nil, uint64(level.GetLogicalCpus()))+"L/"+
				optionalCount(level.PhysicalCores != nil, uint64(level.GetPhysicalCores()))+"C",
		)
	}
	return strings.Join(parts, " · ")
}

// topologyLane finds the native lane for one logical CPU index.
func topologyLane(topology *v1.CPUTopology, index uint32) *v1.CPUTopologyLane {
	for _, lane := range topology.GetLanes() {
		if lane.GetIndex() == index {
			return lane
		}
	}
	return nil
}

func laneDetails(text *detailText, host *v1.Host, cpu *v1.CPU) {
	topology := host.GetCpuTopology()
	if cpu.GetIndex() == aggregateCPU {
		text.measurement("Topology", topologySummary(topology))
		text.measurement("Levels", performanceLevels(topology))
		return
	}
	lane := topologyLane(topology, cpu.GetIndex())
	if lane == nil {
		text.addTone("Topology", "no native lane reported for this CPU", detailWarning)
		return
	}
	text.measurement("Package", optionalSigned(lane.PackageId != nil, lane.GetPackageId()))
	text.measurement("Die", optionalSigned(lane.DieId != nil, lane.GetDieId()))
	text.measurement("Cluster", optionalSigned(lane.ClusterId != nil, lane.GetClusterId()))
	text.measurement("Core", optionalSigned(lane.CoreId != nil, lane.GetCoreId()))
}

// ioPressureSummary is the two-line header over Disks.
func (model *Model) ioPressureSummary(width int) string {
	pressure := model.metadata.GetIoPressure()
	lines := [2]string{
		ui.DescriptionWarning(model.theme, "I/O some", pressureLine2(pressure.GetSome(), pressure != nil)),
		ui.DescriptionWarning(model.theme, "I/O full", pressureLine2(pressure.GetFull(), pressure != nil)),
	}
	if pressure != nil && pressure.GetSome() != nil {
		lines[0] = ui.Description(model.theme, "I/O some", pressureLine(pressure.GetSome()))
	}
	if pressure != nil && pressure.GetFull() != nil {
		lines[1] = ui.Description(model.theme, "I/O full", pressureLine(pressure.GetFull()))
	}
	return ui.Clip(lines[0], width) + "\n" + ui.Clip(lines[1], width)
}

func pressureLine2(line *v1.PressureLine, hasPressure bool) string {
	if line != nil {
		return pressureLine(line)
	}
	if !hasPressure {
		return absentText
	}
	return notMeaningfulText
}

// topologyHeader is the two-line header over CPUs.
func (model *Model) topologyHeader(width int) string {
	host := model.firstHost()
	topology := host.GetCpuTopology()
	first := ui.Description(model.theme, "Topology", topologySummary(topology))
	second := ui.Description(model.theme, "Levels", performanceLevels(topology))
	if topology == nil {
		first = ui.DescriptionWarning(model.theme, "Topology", absentText)
		second = ui.DescriptionWarning(model.theme, "Levels", absentText)
	}
	return ui.Clip(first, width) + "\n" + ui.Clip(second, width)
}

func (model *Model) firstHost() *v1.Host {
	for index := range model.rows.items {
		if host := model.rows.items[index].record.GetHost(); host != nil {
			return host
		}
	}
	return nil
}
