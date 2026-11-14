package observations

import (
	"math"
	"strconv"
	"time"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	aggregateCPU   = math.MaxUint32
	percentScale   = 100
	nanosPerSecond = 1e9
)

const (
	hostLabel       = "Host"
	observedLabel   = "Observed"
	sequenceLabel   = "Sequence"
	stateLabel      = "State"
	unknownText     = "unknown"
	unreportedText  = "not reported"
	zeroUnknownText = "0 / unknown"
)

type metricValue struct {
	text           string
	interpretation string
}

func hostMetrics() []string {
	return []string{
		hostLabel, "Platform", "Kernel", "Logical CPUs", "CPU busy", "Memory total", "Memory available",
		"Memory used", "Swap total", "Swap free", "Load 1m", "Load 5m", "Load 15m", "Boot", "Monotonic clock",
	}
}

func hostCells(row *observationRow, rates map[uint32]float64, cells []string) {
	cells[0] = row.metric
	value := hostMetric(row.metric, row.record.GetHost(), rates)
	cells[1], cells[2] = value.text, value.interpretation
}

func hostMetric(metric string, host *v1.Host, rates map[uint32]float64) metricValue {
	switch metric {
	case hostLabel:
		return metricValue{
			text:           known(host.GetHostname()),
			interpretation: "Operating-system hostname; not stable identity",
		}
	case "Platform":
		return metricValue{
			text:           known(host.GetOs()) + " / " + known(host.GetArch()),
			interpretation: "Native OS and architecture",
		}
	case "Kernel":
		return metricValue{text: known(host.GetKernel()), interpretation: "Native kernel version"}
	case "Logical CPUs":
		return metricValue{
			text:           reportedNumber(uint64(host.GetLogicalCpus())),
			interpretation: "Visible logical indices; not physical topology",
		}
	case "CPU busy":
		return metricValue{
			text:           cpuRate(rates, aggregateCPU),
			interpretation: "Δ busy/total counters; needs two samples; not load",
		}
	case "Memory total":
		return metricValue{text: reportedBytes(host.GetMemoryTotalBytes()), interpretation: "Visible physical capacity"}
	case "Memory available":
		return metricValue{
			text:           reportedBytes(host.GetMemoryAvailableBytes()),
			interpretation: "Platform estimate, not simply free pages",
		}
	case "Memory used":
		if host.GetMemoryTotalBytes() == 0 || host.GetMemoryAvailableBytes() > host.GetMemoryTotalBytes() {
			return metricValue{text: unknownText, interpretation: "Needs valid native total and available values"}
		}
		if host.GetMemoryAvailableBytes() == 0 {
			return metricValue{
				text:           unknownText,
				interpretation: "Available has no scalar presence; zero may be unreported",
			}
		}
		return metricValue{
			text:           ui.Bytes(host.GetMemoryTotalBytes() - host.GetMemoryAvailableBytes()),
			interpretation: "Total minus platform available estimate",
		}
	case "Swap total":
		return metricValue{
			text:           reportedBytes(host.GetSwapTotalBytes()),
			interpretation: "Zero and unavailable are not distinct in wire schema",
		}
	case "Swap free":
		return metricValue{
			text:           reportedBytes(host.GetSwapFreeBytes()),
			interpretation: "Native swap/pagefile counter, when reported",
		}
	case "Load 1m":
		return metricValue{
			text:           optionalLoad(host, "load1"),
			interpretation: "One-minute runnable/uninterruptible average; not percent",
		}
	case "Load 5m":
		return metricValue{text: optionalLoad(host, "load5"), interpretation: "Five-minute native load average"}
	case "Load 15m":
		return metricValue{text: optionalLoad(host, "load15"), interpretation: "Fifteen-minute native load average"}
	case "Boot":
		return metricValue{text: wallTime(host.GetBootUnixNano()), interpretation: "Native boot wall-clock time"}
	case "Monotonic clock":
		return metricValue{
			text:           reportedSeconds(host.GetMonotonicNs()),
			interpretation: "Native monotonic clock; suspend semantics vary",
		}
	}
	return metricValue{text: unknownText, interpretation: "No native field"}
}

func cpuCells(row *observationRow, rates map[uint32]float64, cells []string) {
	cpu := row.cpu
	cells[0] = "CPU " + strconv.FormatUint(uint64(cpu.GetIndex()), 10)
	if cpu.GetIndex() == aggregateCPU {
		cells[0] = "All CPUs"
	}
	cells[1] = cpuRate(rates, cpu.GetIndex())
	cells[2] = seconds(cpu.GetUserNs())
	cells[3] = seconds(cpu.GetSystemNs())
	cells[4] = seconds(cpu.GetIdleNs())
}

func (model *Model) updateCPU(records []*v1.Record) {
	var host *v1.Host
	for _, record := range records {
		if record.GetHost() != nil {
			host = record.GetHost()
			break
		}
	}
	rates := make(map[uint32]float64)
	if host != nil && model.previousHost != nil {
		previous := make(map[uint32]*v1.CPU, len(model.previousHost.GetCpus()))
		for _, cpu := range model.previousHost.GetCpus() {
			previous[cpu.GetIndex()] = cpu
		}
		for _, cpu := range host.GetCpus() {
			if rate, ok := cpuDelta(previous[cpu.GetIndex()], cpu); ok {
				rates[cpu.GetIndex()] = rate
			}
		}
	}
	model.previousHost, model.cpuRates = host, rates
}

// A wrap, reset, non-increasing total, or a missing sample never becomes 0% CPU.
func cpuDelta(before, after *v1.CPU) (float64, bool) {
	if before == nil || after == nil || before.GetIndex() != after.GetIndex() {
		return 0, false
	}
	oldValues, newValues := cpuValues(before), cpuValues(after)
	var total, idle uint64
	for index, old := range oldValues {
		if newValues[index] < old {
			return 0, false
		}
		delta := newValues[index] - old
		if math.MaxUint64-total < delta {
			return 0, false
		}
		total += delta
		if index == 2 || index == 3 {
			idle += delta
		}
	}
	if total == 0 || idle > total {
		return 0, false
	}
	return float64(total-idle) / float64(total) * percentScale, true
}

func cpuValues(cpu *v1.CPU) [8]uint64 {
	return [8]uint64{
		cpu.GetUserNs(), cpu.GetSystemNs(), cpu.GetIdleNs(), cpu.GetIowaitNs(), cpu.GetNiceNs(),
		cpu.GetIrqNs(), cpu.GetSoftirqNs(), cpu.GetStealNs(),
	}
}

func cpuRate(rates map[uint32]float64, index uint32) string {
	if value, exists := rates[index]; exists {
		return strconv.FormatFloat(value, 'f', 1, 64) + "%"
	}
	return "sampling / unknown"
}

func optionalLoad(host *v1.Host, name protoreflect.Name) string {
	message := host.ProtoReflect()
	field := message.Descriptor().Fields().ByName(name)
	if !message.Has(field) {
		return "unavailable (absent)"
	}
	value := message.Get(field).Float()
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return "invalid native value"
	}
	return strconv.FormatFloat(value, 'f', 2, 64)
}

func diagnosticMetrics() []string {
	return []string{
		"Goroutines", "Heap", "RSS", "Allocated", "GC cycles", "Active streams", "Active probes",
		"Collections", "Collection errors", "Collection time", "Broker CPU", "Backpressure", "Retained history",
		"Known dropped events", "Encoded traffic", "Queue depth",
	}
}

func diagnosticCells(metric string, diagnostics *v1.Diagnostics, cells []string) {
	cells[0] = metric
	value := diagnosticMetric(metric, diagnostics)
	cells[1], cells[2] = value.text, value.interpretation
}

func diagnosticMetric(metric string, diagnostics *v1.Diagnostics) metricValue {
	switch metric {
	case "Goroutines":
		return metricValue{text: number(diagnostics.GetGoroutines()), interpretation: "Current broker Go goroutines"}
	case "Heap":
		return metricValue{
			text:           ui.Bytes(diagnostics.GetHeapBytes()),
			interpretation: "Currently allocated broker Go heap",
		}
	case "RSS":
		return metricValue{
			text:           optionalDiagnostic(diagnostics, "rss_bytes", true),
			interpretation: "Native resident memory; absence is unavailable",
		}
	case "Allocated":
		return metricValue{
			text:           ui.Bytes(diagnostics.GetAllocatedBytes()),
			interpretation: "Cumulative Go heap allocation, not current usage",
		}
	case "GC cycles":
		return metricValue{text: number(diagnostics.GetGcCycles()), interpretation: "Completed Go garbage collections"}
	case "Active streams":
		return metricValue{
			text:           number(uint64(diagnostics.GetActiveStreams())),
			interpretation: "Current runtime handlers, including this view",
		}
	case "Active probes":
		return metricValue{
			text:           number(uint64(diagnostics.GetActiveProbes())),
			interpretation: "Current native sources with subscribers",
		}
	case "Collections":
		return metricValue{
			text:           number(diagnostics.GetCollections()),
			interpretation: "Cumulative native collections in this broker",
		}
	case "Collection errors":
		return metricValue{
			text:           number(diagnostics.GetCollectionErrors()),
			interpretation: "Cumulative failed collections; not current health verdict",
		}
	case "Collection time":
		return metricValue{
			text:           seconds(diagnostics.GetCollectionNs()),
			interpretation: "Cumulative collection duration",
		}
	case "Broker CPU":
		return metricValue{
			text:           optionalDiagnostic(diagnostics, "cpu_ns", false),
			interpretation: "Cumulative native CPU time; absence is unavailable",
		}
	case "Backpressure":
		return metricValue{
			text:           number(diagnostics.GetBackpressure()),
			interpretation: "Cumulative observed backpressure",
		}
	case "Retained history":
		return metricValue{
			text:           ui.Bytes(diagnostics.GetHistoryBytes()),
			interpretation: "Transient journal bytes across currently retained sources",
		}
	case "Known dropped events":
		return metricValue{
			text:           number(diagnostics.GetDroppedEvents()),
			interpretation: "Known loss counter; zero does not prove no event loss",
		}
	case "Encoded traffic":
		return metricValue{
			text:           ui.Bytes(diagnostics.GetEncodedBytes()),
			interpretation: "Cumulative encoded response payload",
		}
	case "Queue depth":
		return metricValue{text: number(diagnostics.GetQueueDepth()), interpretation: "Current queued runtime batches"}
	}
	return metricValue{text: unknownText, interpretation: "No native diagnostic field"}
}

func optionalDiagnostic(diagnostics *v1.Diagnostics, name protoreflect.Name, bytesValue bool) string {
	message := diagnostics.ProtoReflect()
	field := message.Descriptor().Fields().ByName(name)
	if !message.Has(field) {
		return "unavailable (absent)"
	}
	value := message.Get(field).Uint()
	if bytesValue {
		return ui.Bytes(value)
	}
	return seconds(value)
}

func metadataMetrics() []string {
	return []string{
		"Broker instance", "Source generation", sequenceLabel, "Native source", "Delivery", observedLabel,
		"Collection start", "Collection end", "Effective interval", "Host identity", "Boot identity", "Namespace",
		"Enumeration", "Wire version", "Broker limit contract", "Console records", "Console view bytes",
		"Console field bytes", "Console record bytes", "Field availability",
	}
}

func metadataCells(row *observationRow, batch *v1.Batch, cells []string) {
	cells[0] = row.metric
	value := metadataMetric(row.metric, batch)
	cells[1], cells[2] = value.text, value.interpretation
}

func metadataMetric(metric string, batch *v1.Batch) metricValue {
	metadata := batch.GetMetadata()
	switch metric {
	case "Broker instance":
		return metricValue{text: known(batch.GetInstanceId()), interpretation: "Runtime lifetime, not host identity"}
	case "Source generation":
		return metricValue{
			text:           known(batch.GetSourceGeneration()),
			interpretation: "Canonical source lifetime; may expire after inactivity",
		}
	case sequenceLabel:
		return metricValue{
			text:           number(batch.GetSequence()),
			interpretation: "Local to this source, not globally ordered",
		}
	case "Native source":
		return metricValue{text: known(metadata.GetSource()), interpretation: "Broker-reported collection facility"}
	case "Delivery":
		return metricValue{
			text:           known(batch.GetSourceType()),
			interpretation: "Broker-reported polling or native provenance",
		}
	case observedLabel:
		return metricValue{
			text:           wallTime(metadata.GetObservedUnixNano()),
			interpretation: "Observation wall-clock time; clock skew is possible",
		}
	case "Collection start":
		return metricValue{
			text:           wallTime(batch.GetCollectionStartUnixNano()),
			interpretation: "Broker collection start",
		}
	case "Collection end":
		return metricValue{text: wallTime(batch.GetCollectionEndUnixNano()), interpretation: "Broker collection end"}
	case "Effective interval":
		return metricValue{
			text:           reportedNumber(uint64(batch.GetIntervalMs())) + " ms",
			interpretation: "Zero means not advertised, not zero-delay sampling",
		}
	case "Host identity":
		return metricValue{
			text:           known(metadata.GetHostId()),
			interpretation: "Absent is unknown; capability inventory may omit host context",
		}
	case "Boot identity":
		return metricValue{text: known(metadata.GetBootId()), interpretation: "Absent is unknown"}
	case "Namespace":
		return metricValue{text: known(metadata.GetNamespace()), interpretation: "Collector-visible namespace only"}
	case "Enumeration":
		return metricValue{
			text:           enumeration(metadata),
			interpretation: "Only explicit true proves enumeration completed",
		}
	case "Wire version":
		return metricValue{
			text:           "not exposed by SDK",
			interpretation: "Do not infer negotiated protocol version from probe version",
		}
	case "Broker limit contract":
		return metricValue{
			text:           "not advertised as typed fields",
			interpretation: "Inspect descriptor cost/reason; console does not guess configured limits",
		}
	case "Console records":
		return metricValue{
			text:           strconv.Itoa(maxRetainedRecords),
			interpretation: "Per committed/staging view; limit stops stream, never silently truncates",
		}
	case "Console view bytes":
		return metricValue{
			text:           ui.Bytes(maxRetainedBytes),
			interpretation: "Per view; SDK committed/staging plus displayed snapshot are separately bounded",
		}
	case "Console field bytes":
		return metricValue{
			text:           ui.Bytes(maxFieldBytes),
			interpretation: "Each string/bytes field, including native record IDs",
		}
	case "Console record bytes":
		return metricValue{
			text:           ui.Bytes(maxRecordBytes),
			interpretation: "Maximum encoded native record retained by this pane",
		}
	case "Field availability":
		return metricValue{
			text:           "schema presence, not discovery",
			interpretation: "Fields tab shows wire schema; actual availability comes from native limitations",
		}
	}
	return metricValue{text: unknownText, interpretation: "Not advertised"}
}

func enumeration(metadata *v1.Metadata) string {
	message := metadata.ProtoReflect()
	field := message.Descriptor().Fields().ByName("enumeration_complete")
	if !message.Has(field) {
		return "unknown (absent)"
	}
	if metadata.GetEnumerationComplete() {
		return "complete (explicit)"
	}
	return "incomplete (explicit)"
}

func observedAge(observed int64, now time.Time) string {
	if observed <= 0 {
		return unknownText
	}
	age := now.Sub(time.Unix(0, observed))
	if age < 0 {
		return "future / clock skew"
	}
	return age.Truncate(time.Second).String()
}

func wallTime(value int64) string {
	if value <= 0 {
		return unreportedText
	}
	return time.Unix(0, value).UTC().Format(time.RFC3339)
}

func number(value uint64) string { return strconv.FormatUint(value, 10) }

func reportedNumber(value uint64) string {
	if value == 0 {
		return zeroUnknownText
	}
	return number(value)
}

func reportedBytes(value uint64) string {
	if value == 0 {
		return zeroUnknownText
	}
	return ui.Bytes(value)
}

func seconds(value uint64) string {
	return strconv.FormatFloat(float64(value)/nanosPerSecond, 'f', 2, 64) + " s"
}

func reportedSeconds(value uint64) string {
	if value == 0 {
		return zeroUnknownText
	}
	return seconds(value)
}

func known(value string) string {
	if value == "" {
		return unreportedText
	}
	return ui.Safe(value)
}
